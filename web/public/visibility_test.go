package public

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nuomiiiii/lite/pkg/config"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestVisibilityFrontendsEmbedded(t *testing.T) {
	for _, root := range []string{"systemUI", "bundledThemes/Lite-theme"} {
		content, _, ok := embeddedFileContent(root, "dist/index.html")
		if !ok || !strings.Contains(string(content), "vanillastatus-visibility") {
			t.Fatalf("missing adapted %s, run bash scripts/build-frontend.sh before Go tests", root)
		}
	}
}

func TestVisibilityThemeDigestIncludesAssetsAndExcludesInstanceFiles(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Lite-theme.json", `{"version":"1.3.1"}`)
	write("dist/index.html", "original")
	write("dist/assets/index.js", "source")
	digest := themeDigest(root)
	write("dist/manifest.json", "local PWA")
	write(".lite/preview-card.jpg", "local preview")
	if digest == "" || themeDigest(root) != digest {
		t.Fatal("instance files changed the theme fingerprint")
	}
	write("dist/assets/index.js", "custom JavaScript")
	if modified := themeDigest(root); modified == "" || modified == digest {
		t.Fatal("same-version JavaScript customization did not change the theme fingerprint")
	}
}

func TestVisibilityPreservesCustomTheme(t *testing.T) {
	for _, version := range []string{"1.3.1", "1.3.2"} {
		t.Run(version, func(t *testing.T) {
			t.Chdir(t.TempDir())
			db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			config.SetDb(db)
			writeInstalledLiteTheme(t, version, "custom-index")
			if err := config.SetMany(map[string]any{config.ThemeKey: DefaultTheme, themeBundleMigrationKey: 1}); err != nil {
				t.Fatal(err)
			}
			if err := EnsureBundledThemes(); err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(DataDir, ThemesDir, DefaultTheme, DistDir, IndexFile)
			if data, err := os.ReadFile(p); err != nil || string(data) != "custom-index" {
				t.Fatal("custom theme was overwritten")
			}
			if key, _ := indexTemplateSourceIdentity(false, DefaultTheme, "dist/index.html"); !strings.HasPrefix(key, "local:") {
				t.Fatalf("custom index source %q", key)
			}
		})
	}
}

func TestVisibilityAdaptedThemeRequiresExactDigest(t *testing.T) {
	t.Chdir(t.TempDir())
	index := strings.Repeat("x", 4260)
	writeInstalledLiteTheme(t, "1.3.1", index)
	root := filepath.Join(DataDir, ThemesDir, DefaultTheme)
	const path = "dist/index.html"
	if useAdaptedTheme(DefaultTheme, path) {
		t.Fatal("matched a customized index by length alone")
	}
	previous := liteThemeDigests
	t.Cleanup(func() { liteThemeDigests = previous })
	liteThemeDigests = map[int64][]string{int64(len(index)): {"another release", themeDigest(root)}}
	if !useAdaptedTheme(DefaultTheme, path) || useAdaptedTheme(DefaultTheme, "dist/manifest.json") {
		t.Fatal("expected only the matching distribution to be served from the bundle")
	}
	assets, err := fs.Glob(PublicFS, "bundledThemes/Lite-theme/dist/assets/*.js.gz")
	if err != nil || len(assets) == 0 {
		t.Fatalf("missing compressed theme scripts: %v", err)
	}
	file := strings.TrimSuffix(strings.TrimPrefix(assets[0], "bundledThemes/Lite-theme/"), ".gz")
	zipped, _, compressed, vary, ok := themeAsset(t.Context(), DefaultTheme, file, true)
	if !ok || !compressed || !vary {
		t.Fatal("gzip variant not served from adapted theme")
	}
	raw, _, compressed, vary, ok := themeAsset(t.Context(), DefaultTheme, file, false)
	if !ok || compressed || !vary || len(raw) == 0 || bytes.Equal(raw, zipped) {
		t.Fatal("missing plain response for a browser without gzip")
	}
	if err := os.WriteFile(filepath.Join(root, DistDir, "custom.js"), []byte("custom"), 0644); err != nil {
		t.Fatal(err)
	}
	if useAdaptedTheme(DefaultTheme, path) {
		t.Fatal("ignored a modified asset")
	}
}
