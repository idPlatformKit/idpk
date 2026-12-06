package dev

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestLoad(t *testing.T) {
	a, err := Load("testdata/app.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"": "api", "worker": "worker", "migrate": "migrate"} {
		got, _, err := a.Process(name)
		if err != nil || got != want {
			t.Errorf("Process(%q) = %q, %v; want %q", name, got, err, want)
		}
	}
	if _, _, err := a.Process("nope"); err == nil || !strings.Contains(err.Error(), "api, worker, migrate") {
		t.Errorf("unknown component: %v", err)
	}

	for name, content := range map[string]string{
		"unknown field": "name: x\ncomponents: {a: {image: a}}\nservice: {}\n",
		"bad name":      "name: X\ncomponents: {a: {image: a}}\n",
		"unknown type":  "name: x\nservices: {c: {type: memcached}}\ncomponents: {a: {image: a}}\n",
		"no components": "name: x\n",
	} {
		p := t.TempDir() + "/app.yaml"
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(p); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// The same variables as in the cluster (see appspec), with the local
// service's values.
func TestEnv(t *testing.T) {
	a, err := Load("testdata/app.yaml")
	if err != nil {
		t.Fatal(err)
	}
	db := Running{Name: "db", Type: "postgres", Conn: local["postgres"].conn("orders_db", "orders_db", "127.0.0.1", "55432")}
	_, env, _ := a.Process("")
	got, err := Env(a, env, []Running{db})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"IDPK_DB_DBNAME=orders_db",
		"IDPK_DB_HOST=127.0.0.1",
		"IDPK_DB_PASSWORD=dev",
		"IDPK_DB_PORT=55432",
		"IDPK_DB_USERNAME=orders_db",
		"DATABASE_URL=postgres://orders_db:dev@127.0.0.1:55432/orders_db",
		"MODE=local",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	if _, err := Env(a, env, nil); err == nil {
		t.Error("want an error when the service isn't running")
	}
	if got := Exports([]string{"A=it's"}); got != "export A='it'\\''s'\n" {
		t.Errorf("Exports: %q", got)
	}
}

// With Docker: IDPK_DOCKER_TESTS=1 go test ./...
func TestDocker(t *testing.T) {
	if os.Getenv("IDPK_DOCKER_TESTS") == "" {
		t.Skip("set IDPK_DOCKER_TESTS=1 to run against Docker")
	}
	ctx := context.Background()
	a, err := Load("testdata/app.yaml")
	if err != nil {
		t.Fatal(err)
	}
	a.Name = "idpk-test"
	d := Docker{Bin: "docker"}
	t.Cleanup(func() { _, _ = d.Down(ctx, a.Name, true) })

	services, err := d.Up(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	_, env, _ := a.Process("")
	vars, err := Env(a, env, services)
	if err != nil {
		t.Fatal(err)
	}
	// The app's DATABASE_URL reaches the database, from inside the container
	// (no psql needed on the host): only the host differs.
	url := ""
	for _, v := range vars {
		if strings.HasPrefix(v, "DATABASE_URL=") {
			url = strings.TrimPrefix(v, "DATABASE_URL=")
		}
	}
	inside := strings.Replace(url, "127.0.0.1:"+services[0].Conn["port"], "127.0.0.1:5432", 1)
	out, err := exec.Command("docker", "exec", services[0].Container, "psql", inside, "-Atc", "select current_user || ' ' || current_database()").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "idpk_test_db idpk_test_db" {
		t.Fatalf("psql %s: %s %v", url, out, err)
	}

	// Up again reuses it, with its data.
	again, err := d.Up(ctx, a)
	if err != nil || again[0].Conn["port"] != services[0].Conn["port"] {
		t.Errorf("second Up: %+v, %v", again, err)
	}
	removed, err := d.Down(ctx, a.Name, true)
	if err != nil || len(removed) != 1 {
		t.Errorf("Down: %v, %v", removed, err)
	}
}
