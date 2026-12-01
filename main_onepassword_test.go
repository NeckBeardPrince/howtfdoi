package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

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
