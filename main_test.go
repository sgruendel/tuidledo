package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestVersionFlagPrintsVersion(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, flag := range []string{"--version", "-version"} {
		t.Run(flag, func(t *testing.T) {
			if got, want := runMain(t, flag), "tuidledo "+version+"\n"; got != want {
				t.Fatalf("output = %q, want %q", got, want)
			}
		})
	}
}

func TestLoadLocalEnvKeepsExistingVariables(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// Setenv registers the cleanup; the variable itself has to start out unset.
	t.Setenv("TUIDLEDO_TEST_NEW", "")
	if err := os.Unsetenv("TUIDLEDO_TEST_NEW"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TUIDLEDO_TEST_EXISTING", "environment")

	loadLocalEnv()
	if _, ok := os.LookupEnv("TUIDLEDO_TEST_NEW"); ok {
		t.Fatal("variable set without an .env.local file")
	}

	data := []byte("TUIDLEDO_TEST_NEW=file\nTUIDLEDO_TEST_EXISTING=file\n")
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	loadLocalEnv()
	if got := os.Getenv("TUIDLEDO_TEST_NEW"); got != "file" {
		t.Fatalf("new variable = %q, want value from .env.local", got)
	}
	if got := os.Getenv("TUIDLEDO_TEST_EXISTING"); got != "environment" {
		t.Fatalf("existing variable = %q, want it to take precedence", got)
	}
}

func runMain(t *testing.T, args ...string) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	oldArgs, oldStdout := os.Args, os.Stdout
	defer func() { os.Args, os.Stdout = oldArgs, oldStdout }()
	os.Args, os.Stdout = append([]string{"tuidledo"}, args...), writer

	main()

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(output)
}
