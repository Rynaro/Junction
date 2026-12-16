package dispatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Rynaro/Junction/internal/identity"
)

func TestAliasEntrypoints(t *testing.T) {
	e := ShellExecutor{ProjectDir: t.TempDir(), CacheDir: t.TempDir(), EidolonVersion: "1.14.0"}
	install := func(root, name string) string {
		path := filepath.Join(root, name, "commands", "run.sh")
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	cache := install(e.CacheDir, "atlas@1.14.0")
	if got, err := e.resolveEntrypoint("locke", ""); got != cache || err != nil {
		t.Fatalf("cache %s: %v", got, err)
	}
	local := install(filepath.Join(e.ProjectDir, ".eidolons"), "locke")
	if got, err := e.resolveEntrypoint("atlas", ""); got != local || err != nil {
		t.Fatalf("local %s: %v", got, err)
	}
	install(filepath.Join(e.ProjectDir, ".eidolons"), "atlas")
	if _, err := e.resolveEntrypoint("locke", ""); !errors.Is(err, ErrEntrypointNotFound) {
		t.Fatalf("conflicting install: %v", err)
	}
}

func TestVersionedImageAliases(t *testing.T) {
	for _, pair := range [][3]string{{"atlas", "locke", "1.14.0"}, {"idg", "orran", "1.11.0"}, {"forge", "ignis", "1.11.0"}, {"vigil", "nashu", "1.9.0"}} {
		for _, id := range pair[:2] {
			if identity.ImageName(id, pair[2]) != pair[0] || identity.ImageName(id, "9.9.9") != pair[1] {
				t.Fatalf("wrong image for %s", id)
			}
		}
	}
	c := ContainerExecutor{}
	t.Setenv("JUNCTION_EIDOLON_IMAGE_LOCKE", "custom:1")
	t.Setenv("JUNCTION_EIDOLON_IMAGE_ATLAS", "")
	got, err := c.resolveImage(context.Background(), "atlas", "1.14.0")
	if err != nil || got != "custom:1" {
		t.Fatalf("override %s: %v", got, err)
	}
	t.Setenv("JUNCTION_EIDOLON_IMAGE_ATLAS", "foreign:1")
	if _, err := c.resolveImage(context.Background(), "locke", "1.14.0"); !errors.Is(err, ErrImageNotAvailable) {
		t.Fatalf("conflicting override: %v", err)
	}
}
