// Command idpk is IdPlatformKit's CLI. Its first command, idpk dev, runs an
// app locally from its app.yaml.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/idPlatformKit/idpk/internal/dev"
)

const usage = `idpk: IdPlatformKit's CLI.

  idpk dev [-f app.yaml] [-c component] [-- command args...]
      Starts the app's services (app.yaml's services) in containers, and
      waits until they answer. With a command, runs it with the environment
      variables of the component, resolved as in the cluster:
        idpk dev -- go run .
        idpk dev -c migrate -- go run . migrate
  idpk dev env [-f app.yaml] [-c component]
      Prints the component's environment as export lines, for a shell or an IDE.
  idpk dev down [-f app.yaml] [--volumes]
      Removes the app's service containers. --volumes deletes their data too.
  idpk version

The component is the only one, or the only exposed one; -c picks another,
or migrate for the app's migration. Containers run with docker, or the
command in IDPK_DOCKER (podman).
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "dev":
		return devCmd(args[1:], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, version())
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "idpk: unknown command %q\n\n%s", args[0], usage)
	return 2
}

func devCmd(args []string, stdout, stderr io.Writer) int {
	sub := ""
	if len(args) > 0 && (args[0] == "env" || args[0] == "down") {
		sub, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("idpk dev", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("f", "app.yaml", "the app's app.yaml")
	component := fs.String("c", "", "the component, or migrate")
	volumes := fs.Bool("volumes", false, "with down: delete the services' data too")
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	if err := fs.Parse(args); err != nil {
		return 2
	}
	command := fs.Args()
	if len(command) > 0 && sub != "" {
		fmt.Fprintf(stderr, "idpk dev %s: unexpected arguments %q\n", sub, command)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fail := func(err error) int {
		fmt.Fprintf(stderr, "idpk dev: %v\n", err)
		return 1
	}

	app, err := dev.Load(*file)
	if err != nil {
		return fail(err)
	}
	docker := dev.Docker{Bin: os.Getenv("IDPK_DOCKER")}
	if docker.Bin == "" {
		docker.Bin = "docker"
	}

	if sub == "down" {
		removed, err := docker.Down(ctx, app.Name, *volumes)
		for _, c := range removed {
			fmt.Fprintf(stderr, "removed %s\n", c)
		}
		if err != nil {
			return fail(err)
		}
		if len(removed) == 0 {
			fmt.Fprintf(stderr, "no services running for %s\n", app.Name)
		}
		return 0
	}

	process, env, err := app.Process(*component)
	if err != nil {
		return fail(err)
	}
	if len(app.Services) > 0 && sub == "" {
		fmt.Fprintf(stderr, "starting the services of %s...\n", app.Name)
	}
	services, err := docker.Up(ctx, app)
	if err != nil {
		return fail(err)
	}
	vars, err := dev.Env(app, env, services)
	if err != nil {
		return fail(fmt.Errorf("%s: %w", process, err))
	}

	if sub == "env" {
		fmt.Fprint(stdout, dev.Exports(vars))
		return 0
	}

	for _, s := range services {
		fmt.Fprintf(stderr, "  %-12s %s on %s:%s (container %s)\n", s.Name, s.Type, s.Conn["host"], s.Conn["port"], s.Container)
	}
	if len(command) == 0 {
		fmt.Fprintf(stderr, "\nThe services keep running. Run the app with the environment of %s:\n  idpk dev -- <command>   (for example: idpk dev -- go run .)\n  eval \"$(idpk dev env)\"\nStop them with idpk dev down.\n", process)
		return 0
	}

	fmt.Fprintf(stderr, "running %s with the environment of %s\n", strings.Join(command, " "), process)
	cmd := exec.Command(command[0], command[1:]...)
	// Later entries win: the app's variables over the shell's.
	cmd.Env = append(os.Environ(), vars...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// Its own process group, signalled as a whole: go run doesn't pass
	// signals on to the program it built, which would outlive it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stop()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	// Ctrl-C or SIGTERM: passed on to the whole group, and idpk waits for
	// the command to exit, as the platform does with a pod.
	go func() {
		for sig := range signals {
			_ = syscall.Kill(-cmd.Process.Pid, sig.(syscall.Signal))
		}
	}()
	if err := cmd.Wait(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		return fail(err)
	}
	return 0
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
