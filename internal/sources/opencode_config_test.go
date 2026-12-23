package sources

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func openCodeEnv(t *testing.T) {
	t.Helper()
	for _, variable := range []string{"OPENCODE_CONFIG", "OPENCODE_CONFIG_DIR", "OPENCODE_CONFIG_CONTENT", "OPENCODE_DISABLE_PROJECT_CONFIG"} {
		t.Setenv(variable, "")
	}
}

func putOpenCodeConfig(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestOpenCodeConfiguredModels(t *testing.T) {
	openCodeEnv(t)
	root := t.TempDir()
	cfg, err := readOpenCodeLayers(root, "", "")
	if err != nil || cfg.Found {
		t.Fatal(cfg, err)
	}
	putOpenCodeConfig(t, filepath.Join(root, "opencode.json"), `{
		"provider":{"ollama":{"options":{"baseURL":"http://localhost:9000/v1"},"models":{"local:3b":{},"local:latest":{}}}}
	}`)
	putOpenCodeConfig(t, filepath.Join(root, "opencode.jsonc"), `// v2 settings
	{
		"providers": {
			"openrouter": {"models":{"vendor/name:free":{}}, "settings":{"note":"quoted \" // /* */"},},
			"unused": {},
		}, /* an inline
		      comment */
		"disabled_providers": ["unused",],
	} // trailing comment`)
	cfg, err = readOpenCodeLayers(root, "", "")
	if err != nil || !cfg.Found || cfg.Model != "" ||
		!slices.Equal(cfg.Providers, []string{"ollama", "openrouter"}) ||
		!slices.Equal(cfg.Models, []string{"ollama/local:3b", "ollama/local:latest", "openrouter/vendor/name:free"}) {
		t.Fatal(cfg, err)
	}
}

func TestOpenCodeConfigPrecedence(t *testing.T) {
	openCodeEnv(t)
	root := t.TempDir()
	dir, project, managed := root+"/global", root+"/project/sub", root+"/managed"
	check := func(want string) {
		t.Helper()
		cfg, err := readOpenCodeLayers(dir, project, managed)
		if err != nil || cfg.Model != want || !slices.Equal(cfg.Providers, []string{"one"}) {
			t.Fatalf("want %s, got %+v err=%v", want, cfg, err)
		}
	}
	putOpenCodeConfig(t, dir+"/opencode.json", `{"model":"one/global"}`)
	check("one/global")
	t.Setenv("OPENCODE_CONFIG", root+"/custom")
	putOpenCodeConfig(t, root+"/custom", `{"model":"one/file"}`)
	check("one/file")
	putOpenCodeConfig(t, root+"/project/opencode.json", `{"model":"one/parent"}`)
	putOpenCodeConfig(t, project+"/opencode.jsonc", `{"model":"one/project"}`)
	check("one/project")
	putOpenCodeConfig(t, root+"/project/.opencode/opencode.json", `{"model":"one/dot"}`)
	check("one/dot")
	t.Setenv("OPENCODE_DISABLE_PROJECT_CONFIG", "1")
	check("one/file")
	t.Setenv("OPENCODE_CONFIG_DIR", root+"/custom-dir")
	putOpenCodeConfig(t, root+"/custom-dir/opencode.json", `{"model":"one/custom"}`)
	check("one/custom")
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"model":"one/inline"}`)
	check("one/inline")
	putOpenCodeConfig(t, managed+"/opencode.json", `{"model":"one/managed"}`)
	check("one/managed")
}

func TestOpenCodeConfigPrivacy(t *testing.T) {
	openCodeEnv(t)
	dir := t.TempDir()
	putOpenCodeConfig(t, dir+"/opencode.json", `{"model":"one/{file:test}", "provider":{"two":{"models":{"{env:SECRET}":{}}},"{env:SECRET}":{}}}`)
	t.Setenv("SECRET", "private")
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"enabled_providers":["two"],"provider":{"two":{"options":{"apiKey":"private"}}}}`)
	cfg, err := readOpenCodeLayers(dir, "", "")
	if err != nil || !cfg.Found || cfg.Model != "" || len(cfg.Models) > 0 || !slices.Equal(cfg.Providers, []string{"two"}) {
		t.Fatal(cfg, err)
	}
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"model":"one/test","broken":"private" /*`)
	cfg, err = readOpenCodeLayers(dir, "", "")
	if err == nil || !cfg.Found || strings.Contains(err.Error(), "private") || cfg.Model != "" || len(cfg.Models) > 0 {
		t.Fatal(cfg, err)
	}
}
