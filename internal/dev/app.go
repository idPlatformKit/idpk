// Package dev runs an app locally: its services in containers, and the app
// with the environment variables it gets in the cluster.
package dev

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/idPlatformKit/Orchestrator/functions/app/appspec"
	"sigs.k8s.io/yaml"
)

// App is an app's app.yaml: its name, and the spec of its App.
type App struct {
	Name string `json:"name"`
	appspec.Spec
}

var appName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// Load reads an app.yaml.
func Load(path string) (*App, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	a := &App{}
	if err := yaml.UnmarshalStrict(b, a); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if !appName.MatchString(a.Name) {
		return nil, fmt.Errorf("%s: name %q: lowercase letters, digits and dashes", path, a.Name)
	}
	if len(a.Components) == 0 {
		return nil, fmt.Errorf("%s: no components", path)
	}
	for name, s := range a.Services {
		if _, ok := appspec.ServiceTypes[s.Type]; !ok {
			return nil, fmt.Errorf("%s: service %q: unknown type %q", path, name, s.Type)
		}
		if _, ok := local[s.Type]; !ok {
			return nil, fmt.Errorf("%s: service %q: idpk dev can't run a %s service yet", path, name, s.Type)
		}
	}
	return a, nil
}

// Migrate is what -c names to run the app's migration.
const Migrate = "migrate"

// Process picks what to run: a component, or the migration. Without a name,
// the only component, or else the only exposed one.
func (a *App) Process(name string) (string, map[string]string, error) {
	if name == Migrate && a.Migrate != nil {
		return Migrate, a.Migrate.Env, nil
	}
	if name != "" {
		c, ok := a.Components[name]
		if !ok {
			return "", nil, fmt.Errorf("no component %q: %s", name, strings.Join(a.processes(), ", "))
		}
		return name, c.Env, nil
	}
	if len(a.Components) == 1 {
		for n, c := range a.Components {
			return n, c.Env, nil
		}
	}
	var exposed []string
	for n, c := range a.Components {
		if c.Expose != nil {
			exposed = append(exposed, n)
		}
	}
	if len(exposed) == 1 {
		return exposed[0], a.Components[exposed[0]].Env, nil
	}
	return "", nil, fmt.Errorf("several components: choose one with -c (%s)", strings.Join(a.processes(), ", "))
}

func (a *App) processes() []string {
	var p []string
	for n := range a.Components {
		p = append(p, n)
	}
	sort.Strings(p)
	if a.Migrate != nil {
		p = append(p, Migrate)
	}
	return p
}
