package plugin

import (
	"embed"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/MoeForge/moejs"
)

// kitPrefix starts the import of a module the host carries for every plugin,
// so that a package need not bring its own copy.
const kitPrefix = "mydouyin:kit/"

//go:embed kit/*.ts
var kitFS embed.FS

// kitModules compiles each module of kit/ once for all plugins, on first
// import. A compiled module is immutable; Link gives each plugin its own graph.
var kitModules = func() map[string]func() (*moejs.Module, error) {
	entries, err := kitFS.ReadDir("kit")
	if err != nil {
		panic(err)
	}
	mods := make(map[string]func() (*moejs.Module, error), len(entries))
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".ts")
		mods[name] = sync.OnceValues(func() (*moejs.Module, error) {
			src, err := kitSource(name)
			if err != nil {
				return nil, err
			}
			return moejs.CompileTS(kitPrefix+name, src)
		})
	}
	return mods
}()

func kitSource(name string) (string, error) {
	src, err := kitFS.ReadFile("kit/" + name + ".ts")
	// A Windows checkout may have turned the line ends.
	return strings.ReplaceAll(string(src), "\r\n", "\n"), err
}

func kitModule(name string) (*moejs.Module, error) {
	compile, ok := kitModules[name]
	if !ok {
		return nil, fmt.Errorf("plugin: no built-in module %q (available: %s)", kitPrefix+name, strings.Join(slices.Sorted(maps.Keys(kitModules)), ", "))
	}
	return compile()
}
