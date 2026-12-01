package config

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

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
		t.Errorf("configSections keys = %v\nFileConfig keys     = %v\nAdd the new option to configSections() in internal/config/skeleton.go", got, want)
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
	if all.Provider != ProviderAnthropic || all.AnthropicModel != ClaudeModel ||
		all.OpenAIModel != GPTModel || all.OllamaBaseURL != DefaultOllamaBaseURL {
		t.Errorf("uncommented skeleton has unexpected values: %+v", all)
	}
	if got := resolveRequestTimeout("", all.RequestTimeout); got != DefaultRequestTimeout {
		t.Errorf("request_timeout example = %v, want default %v", got, DefaultRequestTimeout)
	}
}

func TestExampleConfigFileUpToDate(t *testing.T) {
	data, err := os.ReadFile("../../examples/howtfdoi.example.yaml")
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
	if code := RunCommand("init", &out, &errOut); code != 0 {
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
	if code := RunCommand("init", &out, &errOut); code == 0 {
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
		if got := IsSubcommand(tt.args); got != tt.want {
			t.Errorf("isConfigSubcommand(%v) = %v, want %v", tt.args, got, tt.want)
		}
	}
}

func TestRunConfigCommandExampleAndPath(t *testing.T) {
	path := setConfigHome(t)
	var out, errOut bytes.Buffer
	if code := RunCommand("example", &out, &errOut); code != 0 || out.String() != configSkeleton() {
		t.Errorf("example: exit %d, output matches skeleton: %v", code, out.String() == configSkeleton())
	}
	out.Reset()
	if code := RunCommand("path", &out, &errOut); code != 0 || strings.TrimSpace(out.String()) != path {
		t.Errorf("path: exit %d, got %q, want %q", code, out.String(), path)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("example/path must not create the config file")
	}
}

// fakeOp installs a POSIX shell script as the op binary for one test.
func fakeOp(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake op script needs a POSIX shell")
	}
	path := filepath.Join(t.TempDir(), "op")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0700); err != nil {
		t.Fatal(err)
	}
	old := opCommand
	opCommand = path
	t.Cleanup(func() { opCommand = old })
}

func TestIsOnePasswordRef(t *testing.T) {
	for in, want := range map[string]bool{
		"op://Private/Anthropic/credential": true,
		"sk-ant-abc":                        false,
		"":                                  false,
		"OP://Private/x/y":                  false,
	} {
		if got := isOnePasswordRef(in); got != want {
			t.Errorf("isOnePasswordRef(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestReadOnePasswordSecret(t *testing.T) {
	// Echo the reference back so the test sees exactly what op received.
	fakeOp(t, `[ "$1" = read ] && [ "$2" = --no-newline ] && [ $# -eq 3 ] || exit 2
printf 'key-for:%s' "$3"
`)
	ref := "op://Private/My Anthropic Key/credential" // spaces must survive as one argument
	got, err := readOnePasswordSecret(ref)
	if err != nil {
		t.Fatal(err)
	}
	if got != "key-for:"+ref {
		t.Errorf("got %q, want %q", got, "key-for:"+ref)
	}
}

func TestReadOnePasswordSecretTrimsNewline(t *testing.T) {
	fakeOp(t, "printf 'sk-test\\n'\n")
	if got, err := readOnePasswordSecret("op://v/i/f"); err != nil || got != "sk-test" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestReadOnePasswordSecretErrors(t *testing.T) {
	t.Run("op fails", func(t *testing.T) {
		fakeOp(t, "echo 'not signed in' >&2; exit 1\n")
		_, err := readOnePasswordSecret("op://v/i/f")
		if err == nil || !strings.Contains(err.Error(), "op://v/i/f") {
			t.Errorf("err = %v, want an error naming the reference", err)
		}
	})
	t.Run("empty value", func(t *testing.T) {
		fakeOp(t, "exit 0\n")
		if _, err := readOnePasswordSecret("op://v/i/f"); err == nil {
			t.Error("empty secret accepted, want error")
		}
	})
	t.Run("op not installed", func(t *testing.T) {
		old := opCommand
		opCommand = "howtfdoi-test-no-such-op"
		t.Cleanup(func() { opCommand = old })
		_, err := readOnePasswordSecret("op://v/i/f")
		if err == nil || !strings.Contains(err.Error(), "brew install 1password-cli") {
			t.Errorf("err = %v, want an install hint", err)
		}
	})
	t.Run("control character", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "ran")
		fakeOp(t, "touch '"+marker+"'\n")
		if _, err := readOnePasswordSecret("op://v/i/f\nx"); err == nil {
			t.Error("reference with a newline accepted, want error")
		}
		if _, err := os.Stat(marker); err == nil {
			t.Error("op ran for an invalid reference")
		}
	})
}

// Rewriting the config must tighten an existing file that was world-readable,
// since os.WriteFile only applies the mode when it creates a file.
func TestSaveConfigFileTightensExistingPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions not honored on Windows")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := FilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("provider: openai\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if warning := configPermissionWarning(path); warning == "" {
		t.Error("expected a permission warning for a 0644 config file")
	}

	if err := saveConfigFile(FileConfig{Provider: ProviderAnthropic, AnthropicKey: "k"}); err != nil {
		t.Fatalf("saveConfigFile() error = %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("config permissions = %v, want 0600", info.Mode().Perm())
	}
	if warning := configPermissionWarning(path); warning != "" {
		t.Errorf("unexpected warning after save: %s", warning)
	}
	// No temp files left behind
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".howtfdoi-") {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}

// A config file that fails to parse must be reported, not treated as empty
// (which would trigger first-run setup and overwrite it).
func TestReadConfigFileParseError(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := FilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("provider: [unclosed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readConfigFile(); err == nil {
		t.Fatal("readConfigFile() error = nil, want parse error")
	}
}

func TestReadConfigFileMissingIsNotAnError(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	fc, err := readConfigFile()
	if err != nil {
		t.Fatalf("readConfigFile() error = %v, want nil for a missing file", err)
	}
	if fc != (FileConfig{}) {
		t.Errorf("readConfigFile() = %+v, want zero value", fc)
	}
}

// First-run setup must keep settings it did not ask about.
func TestRunFirstTimeSetupMergesExistingConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	existing := FileConfig{
		OpenAIKey:      "sk-openai-existing",
		OllamaModel:    "qwen",
		RequestTimeout: "2m",
	}

	fc, err := runFirstTimeSetup(existing, bufio.NewReader(strings.NewReader("1\nsk-ant-new\n")))
	if err != nil {
		t.Fatalf("runFirstTimeSetup() error = %v", err)
	}
	if fc.Provider != ProviderAnthropic || fc.AnthropicKey != "sk-ant-new" {
		t.Errorf("new answers not applied: %+v", fc)
	}
	if fc.OpenAIKey != existing.OpenAIKey || fc.OllamaModel != existing.OllamaModel || fc.RequestTimeout != existing.RequestTimeout {
		t.Errorf("existing settings lost: %+v", fc)
	}

	saved, err := readConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	if saved.OpenAIKey != existing.OpenAIKey {
		t.Errorf("saved config lost the OpenAI key: %+v", saved)
	}
}

func TestNormalizeProvider(t *testing.T) {
	tests := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"anthropic", ProviderAnthropic, true},
		{"Claude", ProviderAnthropic, true},
		{"openai", ProviderOpenAI, true},
		{"ChatGPT", ProviderOpenAI, true},
		{" lmstudio ", ProviderLMStudio, true},
		{"ollama", ProviderOllama, true},
		{"gemini", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		got, ok := normalizeProvider(tt.in)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("normalizeProvider(%q) = (%q, %v), want (%q, %v)", tt.in, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestResolveProviderPriority(t *testing.T) {
	t.Run("env wins and disables auto-detect", func(t *testing.T) {
		t.Setenv("HOWTFDOI_AI_PROVIDER", "chatgpt")
		p, auto := resolveProvider(FileConfig{Provider: "ollama"})
		if p != ProviderOpenAI || auto {
			t.Errorf("got (%q, %v), want (openai, false)", p, auto)
		}
	})
	t.Run("config alias claude accepted", func(t *testing.T) {
		t.Setenv("HOWTFDOI_AI_PROVIDER", "")
		p, auto := resolveProvider(FileConfig{Provider: "claude"})
		if p != ProviderAnthropic || !auto {
			t.Errorf("got (%q, %v), want (anthropic, true)", p, auto)
		}
	})
	t.Run("config local provider", func(t *testing.T) {
		t.Setenv("HOWTFDOI_AI_PROVIDER", "")
		p, _ := resolveProvider(FileConfig{Provider: "ollama"})
		if p != ProviderOllama {
			t.Errorf("got %q, want ollama", p)
		}
	})
	t.Run("default", func(t *testing.T) {
		t.Setenv("HOWTFDOI_AI_PROVIDER", "")
		p, auto := resolveProvider(FileConfig{})
		if p != ProviderAnthropic || !auto {
			t.Errorf("got (%q, %v), want (anthropic, true)", p, auto)
		}
	})
}

func TestApplyProviderSettingsModels(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("HOWTFDOI_ANTHROPIC_MODEL", "")
	t.Setenv("HOWTFDOI_OPENAI_MODEL", "env-gpt")

	cfg := Config{Provider: ProviderAnthropic}
	applyProviderSettings(&cfg, FileConfig{AnthropicKey: "file-key", AnthropicModel: "claude-custom"})
	if cfg.APIKey != "file-key" || cfg.Model != "claude-custom" {
		t.Errorf("anthropic settings = %+v", cfg)
	}

	cfg = Config{Provider: ProviderAnthropic}
	applyProviderSettings(&cfg, FileConfig{})
	if cfg.Model != ClaudeModel {
		t.Errorf("default anthropic model = %q, want %q", cfg.Model, ClaudeModel)
	}

	cfg = Config{Provider: ProviderOpenAI}
	applyProviderSettings(&cfg, FileConfig{OpenAIModel: "file-gpt"})
	if cfg.Model != "env-gpt" {
		t.Errorf("env model should win, got %q", cfg.Model)
	}

	cfg = Config{Provider: ProviderOllama}
	applyProviderSettings(&cfg, FileConfig{})
	if cfg.BaseURL != DefaultOllamaBaseURL || cfg.Model != DefaultOllamaModel || cfg.APIKey != "" {
		t.Errorf("ollama defaults = %+v", cfg)
	}
}

func TestResolveReasoningEffort(t *testing.T) {
	tests := []struct {
		model, configured, want string
	}{
		{GPTModel, "", DefaultOpenAIReasoningEffort},
		{GPTModel, "low", "low"},
		{"gpt-4o-mini", "", ""},
		{"gpt-4o-mini", "medium", "medium"},
	}
	for _, tt := range tests {
		if got := ResolveReasoningEffort(tt.model, tt.configured); got != tt.want {
			t.Errorf("resolveReasoningEffort(%q, %q) = %q, want %q", tt.model, tt.configured, got, tt.want)
		}
	}
}

func TestApplyProviderSettingsReasoningEffort(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("HOWTFDOI_OPENAI_MODEL", "")
	t.Setenv("HOWTFDOI_OPENAI_REASONING_EFFORT", "")

	cfg := Config{Provider: ProviderOpenAI}
	applyProviderSettings(&cfg, FileConfig{})
	if cfg.Model != GPTModel || cfg.ReasoningEffort != DefaultOpenAIReasoningEffort {
		t.Errorf("defaults = model %q effort %q", cfg.Model, cfg.ReasoningEffort)
	}

	cfg = Config{Provider: ProviderOpenAI}
	applyProviderSettings(&cfg, FileConfig{OpenAIModel: "gpt-4o-mini"})
	if cfg.ReasoningEffort != "" {
		t.Errorf("non-default model should not get a default effort, got %q", cfg.ReasoningEffort)
	}

	t.Setenv("HOWTFDOI_OPENAI_REASONING_EFFORT", "low")
	cfg = Config{Provider: ProviderOpenAI}
	applyProviderSettings(&cfg, FileConfig{OpenAIReasoningEffort: "high"})
	if cfg.ReasoningEffort != "low" {
		t.Errorf("env effort should win, got %q", cfg.ReasoningEffort)
	}
}

// Vuln 4: the state directory holding the history file must be 0700,
// matching the config directory's treatment.
func TestSetupConfigStateDirPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions not honored on Windows")
	}
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOWTFDOI_AI_PROVIDER", "lmstudio")

	Setup(false)

	info, err := os.Stat(filepath.Join(stateHome, "howtfdoi"))
	if err != nil {
		t.Fatalf("state directory not created: %v", err)
	}
	if info.Mode().Perm() != 0700 {
		t.Errorf("state directory permissions = %v, want 0700", info.Mode().Perm())
	}
}

// Test config file operations
func TestConfigFileOperations(t *testing.T) {
	// Create temp directory for testing
	tempDir := t.TempDir()
	oldConfigDir := os.Getenv("XDG_CONFIG_HOME")
	os.Setenv("XDG_CONFIG_HOME", tempDir)
	defer os.Setenv("XDG_CONFIG_HOME", oldConfigDir)

	// Test saving config
	t.Run("save config", func(t *testing.T) {
		config := FileConfig{
			Provider:     "anthropic",
			AnthropicKey: "test-key",
			OpenAIKey:    "openai-test-key",
		}

		err := saveConfigFile(config)
		if err != nil {
			t.Fatalf("saveConfigFile() error = %v", err)
		}

		// Check if file exists
		configPath := filepath.Join(tempDir, "howtfdoi", configFileName)
		if _, err := os.Stat(configPath); os.IsNotExist(err) {
			t.Fatal("Config file was not created")
		}

		// Check permissions (POSIX-only — Windows doesn't honor 0600)
		info, _ := os.Stat(configPath)
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Errorf("Config file permissions = %v, want 0600", info.Mode().Perm())
		}

		// Check .gitignore was created
		gitignorePath := filepath.Join(tempDir, "howtfdoi", ".gitignore")
		if _, err := os.Stat(gitignorePath); os.IsNotExist(err) {
			t.Fatal(".gitignore file was not created")
		}
	})

	// Test loading config
	t.Run("load config", func(t *testing.T) {
		config := loadConfigFile()
		if config.Provider != "anthropic" {
			t.Errorf("loaded Provider = %v, want anthropic", config.Provider)
		}
		if config.AnthropicKey != "test-key" {
			t.Errorf("loaded AnthropicKey = %v, want test-key", config.AnthropicKey)
		}
	})

	// Test loading non-existent config
	t.Run("load non-existent config", func(t *testing.T) {
		os.Setenv("XDG_CONFIG_HOME", filepath.Join(tempDir, "nonexistent"))
		config := loadConfigFile()
		if config.Provider != "" {
			t.Errorf("Expected empty config, got %+v", config)
		}
	})
}

// Test getDataDirectory
func TestGetDataDirectory(t *testing.T) {
	tests := []struct {
		name    string
		envVar  string
		wantDir string
		goos    string
	}{
		{
			name:    "XDG_STATE_HOME set",
			envVar:  "/custom/state",
			wantDir: "/custom/state/howtfdoi",
			goos:    "linux",
		},
		{
			name:    "default Linux",
			envVar:  "",
			wantDir: filepath.Join(os.Getenv("HOME"), ".local", "state", "howtfdoi"),
			goos:    "linux",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Save and restore env var
			oldXDG := os.Getenv("XDG_STATE_HOME")
			os.Setenv("XDG_STATE_HOME", tt.envVar)
			defer os.Setenv("XDG_STATE_HOME", oldXDG)

			got := getDataDirectory()
			if got != tt.wantDir && tt.envVar == "" {
				// For empty env var, just check it contains expected suffix
				if !strings.HasSuffix(got, filepath.Join(".local", "state", "howtfdoi")) {
					t.Errorf("getDataDirectory() = %v, want suffix %v", got, filepath.Join(".local", "state", "howtfdoi"))
				}
			} else if tt.envVar != "" && got != tt.wantDir {
				t.Errorf("getDataDirectory() = %v, want %v", got, tt.wantDir)
			}
		})
	}
}

// TestResolveRequestTimeout verifies timeout resolution priority and parsing.
func TestResolveRequestTimeout(t *testing.T) {
	tests := []struct {
		name    string
		envVal  string
		fileVal string
		want    time.Duration
	}{
		{"env takes precedence", "30s", "2m", 30 * time.Second},
		{"file used when env empty", "", "2m", 2 * time.Minute},
		{"default when both empty", "", "", DefaultRequestTimeout},
		{"negative env (no timeout)", "-1s", "", -1 * time.Second},
		{"invalid env falls back to default", "notaduration", "", DefaultRequestTimeout},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveRequestTimeout(tt.envVal, tt.fileVal)
			if got != tt.want {
				t.Errorf("resolveRequestTimeout(%q, %q) = %v, want %v", tt.envVal, tt.fileVal, got, tt.want)
			}
		})
	}
}
