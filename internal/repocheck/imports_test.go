// SPDX-License-Identifier: MIT

package repocheck

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const (
	module        = "github.com/astro05/AgentBell"
	updatePackage = module + "/internal/update"
)

// networkPackages are the standard packages that mean "this code can reach the network" (PRD I8).
var networkPackages = []string{"net/http", "crypto/tls"}

func TestNetworkOnlyInUpdate(t *testing.T) {
	t.Run("SPEC-001-AC-38 only internal/update depends on net/http or crypto/tls", func(t *testing.T) {
		root := repoRoot(t)
		for _, goos := range []string{"linux", "darwin", "windows"} {
			graph := importGraph(t, root, goos)
			for pkg := range graph {
				if !strings.HasPrefix(pkg, module+"/") || inUpdate(pkg) {
					continue
				}
				if path := pathToNetwork(graph, pkg); path != nil {
					t.Errorf("GOOS=%s: %s", goos, strings.Join(path, " -> "))
				}
			}
		}
	})
}

func inUpdate(pkg string) bool {
	return pkg == updatePackage || strings.HasPrefix(pkg, updatePackage+"/")
}

// importGraph maps every package the module's packages build from (standard library included)
// to its direct imports, for one GOOS, built without cgo as releases are.
func importGraph(t *testing.T, root, goos string) map[string][]string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "list", "-deps", "-f", "{{.ImportPath}} {{join .Imports \" \"}}", "./...")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS="+goos, "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list (GOOS=%s): %v", goos, errors.Join(err, ctx.Err()))
	}
	graph := map[string][]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		graph[fields[0]] = fields[1:]
	}
	return graph
}

// pathToNetwork returns an import path from pkg to a network package that doesn't pass through
// internal/update, or nil when there is none.
func pathToNetwork(graph map[string][]string, pkg string) []string {
	parent := map[string]string{pkg: ""}
	queue := []string{pkg}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, n := range networkPackages {
			if p == n {
				var path []string
				for ; p != ""; p = parent[p] {
					path = append([]string{p}, path...)
				}
				return path
			}
		}
		for _, imp := range graph[p] {
			if _, seen := parent[imp]; !seen && !inUpdate(imp) {
				parent[imp] = p
				queue = append(queue, imp)
			}
		}
	}
	return nil
}
