package dev

import (
	"fmt"
	"sort"
	"strings"

	"github.com/idPlatformKit/Orchestrator/functions/app/appspec"
)

// Env is the environment a process of the app gets: the same variables,
// resolved by the same code, as in the cluster, with the values of the local
// services. NAME=value pairs, in order.
func Env(a *App, env map[string]string, services []Running) ([]string, error) {
	vars, _, err := appspec.ResolveEnv(env, a.Services)
	if err != nil {
		return nil, err
	}
	byName := map[string]Running{}
	for _, s := range services {
		byName[s.Name] = s
	}
	return appspec.Values(vars, func(k appspec.ServiceKey) (string, error) {
		s, ok := byName[k.Service]
		if !ok {
			return "", fmt.Errorf("service %s isn't running", k.Service)
		}
		v, ok := s.Conn[k.Key]
		if !ok {
			return "", fmt.Errorf("service %s has no key %s", k.Service, k.Key)
		}
		return v, nil
	})
}

// Exports formats an environment for a POSIX shell: export NAME='value'.
func Exports(env []string) string {
	var b strings.Builder
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		fmt.Fprintf(&b, "export %s='%s'\n", k, strings.ReplaceAll(v, "'", `'\''`))
	}
	return b.String()
}

func sortedKeys[K ~string, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}
