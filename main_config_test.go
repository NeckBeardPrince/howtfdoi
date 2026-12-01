package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// fileConfigKeys returns the YAML keys of every FileConfig field.
func fileConfigKeys(t *testing.T) []string {
	t.Helper()
	var keys []string
	typ := reflect.TypeFor[FileConfig]()
	for i := range typ.NumField() {
		tag := typ.Field(i).Tag.Get("yaml")
		key, _, _ := strings.Cut(tag, ",")
		if key == "" || key == "-" {
			t.Fatalf("FileConfig.%s has no yaml key", typ.Field(i).Name)
		}
		keys = append(keys, key)
	}
	return keys
}

func skeletonKeys() []string {
	var keys []string
	for _, s := range configSections() {
		for _, o := range s.Options {
			keys = append(keys, o.Key)
		}
	}
	return keys
}

// A FileConfig field without a configSections entry would never show up in
// `config example`, `config init`, or `config update`.
func TestConfigSectionsCoverFileConfig(t *testing.T) {
	want := fileConfigKeys(t)
	got := skeletonKeys()
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("configSections keys = %v\nFileConfig keys     = %v\nAdd the new option to configSections() in main.go", got, want)
	}
}

// uncommentOptions turns "# key: value" lines for known keys into "key: value".
func uncommentOptions(s string) string {
	for _, k := range skeletonKeys() {
		re := regexp.MustCompile(`(?m)^# (` + regexp.QuoteMeta(k) + `:)`)
		s = re.ReplaceAllString(s, "$1")
	}
	return s
}

func TestConfigSkeletonParses(t *testing.T) {
	skel := configSkeleton()

	// As written, every option is commented out, so nothing overrides defaults.
	var fc FileConfig
	if err := yaml.Unmarshal([]byte(skel), &fc); err != nil {
		t.Fatalf("skeleton does not parse: %v", err)
	}
	if fc != (FileConfig{}) {
		t.Errorf("skeleton sets values, want all commented out: %+v", fc)
	}

	// Uncommented, every key must be a real FileConfig field with a valid value.
	dec := yaml.NewDecoder(strings.NewReader(uncommentOptions(skel)))
	dec.KnownFields(true)
	var all FileConfig
	if err := dec.Decode(&all); err != nil {
		t.Fatalf("uncommented skeleton does not parse strictly: %v", err)
	}
	if all.Provider != providerAnthropic || all.AnthropicModel != claudeModel ||
		all.OpenAIModel != gptModel || all.OllamaBaseURL != defaultOllamaBaseURL {
		t.Errorf("uncommented skeleton has unexpected values: %+v", all)
	}
	if got := resolveRequestTimeout("", all.RequestTimeout); got != defaultRequestTimeout {
		t.Errorf("request_timeout example = %v, want default %v", got, defaultRequestTimeout)
	}
}

func TestExampleConfigFileUpToDate(t *testing.T) {
	data, err := os.ReadFile("howtfdoi.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != configSkeleton() {
		t.Error("howtfdoi.example.yaml is stale. Run: make example-config")
	}
}

func TestMissingConfigOptions(t *testing.T) {
	data := []byte("provider: openai\n  # openai_model: gpt-6-sol\n# my note about anthropic_model: nothing\n")
	var missing []string
	for _, o := range missingConfigOptions(data) {
		missing = append(missing, o.Key)
	}
	for _, present := range []string{"provider", "openai_model"} {
		if slices.Contains(missing, present) {
			t.Errorf("%s reported missing, but it is in the file", present)
		}
	}
	// A key mentioned mid-comment is not an option line.
	if !slices.Contains(missing, "anthropic_model") {
		t.Error("anthropic_model should be missing: it only appears inside a comment sentence")
	}
	// A key must not match a longer key that starts with it.
	if !slices.Contains(missing, "openai_reasoning_effort") {
		t.Error("openai_reasoning_effort should be missing")
	}
}

func setConfigHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	return filepath.Join(dir, "howtfdoi", configFileName)
}

func TestInitConfigFile(t *testing.T) {
	path := setConfigHome(t)

	var out, errOut bytes.Buffer
	if code := runConfigCommand("init", &out, &errOut); code != 0 {
		t.Fatalf("init exit %d: %s", code, errOut.String())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != configSkeleton() {
		t.Error("init did not write the skeleton")
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0600 {
			t.Errorf("config mode = %v, want 0600", info.Mode().Perm())
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), ".gitignore")); err != nil {
		t.Errorf("init did not create .gitignore: %v", err)
	}

	// A second init must refuse and leave the file alone.
	if err := os.WriteFile(path, []byte("provider: openai\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if code := runConfigCommand("init", &out, &errOut); code == 0 {
		t.Error("init over an existing file succeeded, want failure")
	}
	if data, _ := os.ReadFile(path); string(data) != "provider: openai\n" {
		t.Errorf("init modified an existing file: %q", data)
	}
}

func TestUpdateConfigFileAppendsMissingOptions(t *testing.T) {
	path := setConfigHome(t)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	original := "# my own note\nprovider: openai\nopenai_api_key: sk-test\n# openai_model: gpt-6-sol" // no trailing newline
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}

	added, created, err := updateConfigFile(path)
	if err != nil || created {
		t.Fatalf("update: added=%v created=%v err=%v", added, created, err)
	}
	for _, k := range []string{"provider", "openai_api_key", "openai_model"} {
		if slices.Contains(added, k) {
			t.Errorf("update re-added %s, which was already in the file", k)
		}
	}
	if !slices.Contains(added, "openai_reasoning_effort") || !slices.Contains(added, "disable_history") {
		t.Errorf("update did not add missing options: %v", added)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), original+"\n") {
		t.Errorf("update changed existing content:\n%s", data)
	}
	// The user's values are unchanged and the new options stay commented out.
	var fc FileConfig
	if err = yaml.Unmarshal(data, &fc); err != nil {
		t.Fatalf("updated file does not parse: %v", err)
	}
	if fc != (FileConfig{Provider: "openai", OpenAIKey: "sk-test"}) {
		t.Errorf("updated file values = %+v", fc)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0600 {
			t.Errorf("config mode = %v, want 0600", info.Mode().Perm())
		}
	}

	// Running update again adds nothing.
	added, _, err = updateConfigFile(path)
	if err != nil || len(added) != 0 {
		t.Errorf("second update added %v (err %v), want nothing", added, err)
	}
}

func TestUpdateConfigFileCreatesMissingFile(t *testing.T) {
	path := setConfigHome(t)
	_, created, err := updateConfigFile(path)
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if data, _ := os.ReadFile(path); string(data) != configSkeleton() {
		t.Error("update on a missing file did not write the skeleton")
	}
}

func TestUpdateConfigFileLeavesInvalidYAMLAlone(t *testing.T) {
	path := setConfigHome(t)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	bad := "provider: [unclosed\n"
	if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := updateConfigFile(path); err == nil {
		t.Error("update of invalid YAML succeeded, want error")
	}
	if data, _ := os.ReadFile(path); string(data) != bad {
		t.Errorf("invalid file was modified: %q", data)
	}
}

func TestUpdateConfigFileFollowsSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra privileges on Windows")
	}
	path := setConfigHome(t)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "dotfiles-howtfdoi.yaml")
	if err := os.WriteFile(target, []byte("provider: anthropic\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}

	if _, _, err := updateConfigFile(path); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("config symlink was replaced by a regular file")
	}
	if data, _ := os.ReadFile(target); !strings.Contains(string(data), "# disable_history: false") {
		t.Errorf("symlink target was not updated:\n%s", data)
	}
}

func TestIsConfigSubcommand(t *testing.T) {
	tests := []struct {
		args []string
		want bool
	}{
		{[]string{"config", "init"}, true},
		{[]string{"config", "update"}, true},
		{[]string{"config", "example"}, true},
		{[]string{"config", "path"}, true},
		{[]string{"config"}, false},
		{[]string{"config", "git", "user", "name"}, false}, // a real question
		{[]string{"config", "nginx"}, false},
		{[]string{"list", "files"}, false},
	}
	for _, tt := range tests {
		if got := isConfigSubcommand(tt.args); got != tt.want {
			t.Errorf("isConfigSubcommand(%v) = %v, want %v", tt.args, got, tt.want)
		}
	}
}

func TestRunConfigCommandExampleAndPath(t *testing.T) {
	path := setConfigHome(t)
	var out, errOut bytes.Buffer
	if code := runConfigCommand("example", &out, &errOut); code != 0 || out.String() != configSkeleton() {
		t.Errorf("example: exit %d, output matches skeleton: %v", code, out.String() == configSkeleton())
	}
	out.Reset()
	if code := runConfigCommand("path", &out, &errOut); code != 0 || strings.TrimSpace(out.String()) != path {
		t.Errorf("path: exit %d, got %q, want %q", code, out.String(), path)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("example/path must not create the config file")
	}
}
