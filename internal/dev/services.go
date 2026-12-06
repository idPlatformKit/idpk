package dev

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"time"
)

// localService is how a type of service runs locally: a container, and its
// connection details, with the same keys as the <app>-<service>-conn Secret
// in the cluster.
type localService struct {
	image string
	port  string // the container's port
	env   func(user, db string) []string
	// conn gives the connection details, from where the port is published.
	conn func(user, db, host, port string) map[string]string
	// ready reports whether the service answers.
	ready []string
}

// The local images follow the major version the platform runs.
var local = map[string]localService{
	"postgres": {
		image: "postgres:18",
		port:  "5432",
		env: func(user, db string) []string {
			return []string{"POSTGRES_USER=" + user, "POSTGRES_PASSWORD=" + password, "POSTGRES_DB=" + db}
		},
		conn: func(user, db, host, port string) map[string]string {
			return map[string]string{"host": host, "port": port, "dbname": db, "username": user, "password": password}
		},
		// Over TCP: while the image initializes the database, its temporary
		// server only listens on a Unix socket.
		ready: []string{"pg_isready", "-h", "127.0.0.1", "-q"},
	},
}

// A local development password, like the cluster's dev-mode services: the
// service is only published on 127.0.0.1.
const password = "dev"

// Labels on what idpk dev creates.
const (
	labelApp     = "io.idplatformkit.app"
	labelService = "io.idplatformkit.service"
)

// Running is a service started locally.
type Running struct {
	Name      string // in app.yaml
	Type      string
	Container string
	Conn      map[string]string
}

// Docker runs services with the docker CLI.
type Docker struct {
	// Bin is the docker binary: docker, or a compatible one (podman).
	Bin string
}

func (d Docker) run(ctx context.Context, args ...string) (string, error) {
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, d.Bin, args...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errOut.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s %s: %s", d.Bin, args[0], msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// Container is the name of a service's container, and of its volume.
func Container(app, service string) string { return "idpk-" + app + "-" + service }

// names in Postgres: <app>_<service>, as the cluster's <namespace>_<name>
// are, so that they're safe in a URL.
func dbName(app, service string) string {
	return strings.ReplaceAll(app+"_"+service, "-", "_")
}

// Up starts the app's services, or reuses the running ones, and waits until
// they answer.
func (d Docker) Up(ctx context.Context, a *App) ([]Running, error) {
	var out []Running
	for _, name := range sortedKeys(a.Services) {
		typ := a.Services[name].Type
		l := local[typ]
		c := Container(a.Name, name)
		user := dbName(a.Name, name)

		state, err := d.run(ctx, "container", "inspect", "-f", "{{.State.Running}} {{.Config.Image}}", c)
		switch {
		case err != nil:
			args := []string{"run", "-d", "--name", c,
				"--label", labelApp + "=" + a.Name, "--label", labelService + "=" + name,
				"-v", c + ":/var/lib/postgresql",
				"-p", "127.0.0.1::" + l.port}
			for _, e := range l.env(user, user) {
				args = append(args, "-e", e)
			}
			if _, err := d.run(ctx, append(args, l.image)...); err != nil {
				return nil, fmt.Errorf("service %s: %w", name, err)
			}
		case strings.HasPrefix(state, "false"):
			if _, err := d.run(ctx, "start", c); err != nil {
				return nil, fmt.Errorf("service %s: %w", name, err)
			}
		}
		if img := strings.TrimPrefix(strings.TrimPrefix(state, "true "), "false "); err == nil && img != l.image {
			return nil, fmt.Errorf("service %s: the container %s runs %s, not %s: remove it with idpk dev down", name, c, img, l.image)
		}

		hostPort, err := d.run(ctx, "port", c, l.port+"/tcp")
		if err != nil {
			return nil, fmt.Errorf("service %s: %w", name, err)
		}
		// One line per address; the first is 127.0.0.1:<port>.
		host, port, err := net.SplitHostPort(strings.Split(hostPort, "\n")[0])
		if err != nil {
			return nil, fmt.Errorf("service %s: port %q: %w", name, hostPort, err)
		}
		if err := d.wait(ctx, c, l.ready); err != nil {
			return nil, fmt.Errorf("service %s: %w", name, err)
		}
		out = append(out, Running{Name: name, Type: typ, Container: c, Conn: l.conn(user, user, host, port)})
	}
	return out, nil
}

func (d Docker) wait(ctx context.Context, container string, check []string) error {
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := d.run(ctx, append([]string{"exec", container}, check...)...); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			logs, _ := d.run(ctx, "logs", "--tail", "20", container)
			return fmt.Errorf("not ready after 60s; its last logs:\n%s", logs)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// Down removes the app's service containers, and their volumes when
// volumes is set: the data goes with them.
func (d Docker) Down(ctx context.Context, app string, volumes bool) ([]string, error) {
	ids, err := d.run(ctx, "ps", "-aq", "--filter", "label="+labelApp+"="+app)
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, id := range strings.Fields(ids) {
		name, err := d.run(ctx, "container", "inspect", "-f", "{{.Name}}", id)
		if err != nil {
			return removed, err
		}
		name = strings.TrimPrefix(name, "/")
		if _, err := d.run(ctx, "rm", "-f", id); err != nil {
			return removed, err
		}
		if volumes {
			// The volume is named after the container.
			if _, err := d.run(ctx, "volume", "rm", name); err != nil && !errors.Is(err, context.Canceled) {
				return removed, err
			}
		}
		removed = append(removed, name)
	}
	return removed, nil
}
