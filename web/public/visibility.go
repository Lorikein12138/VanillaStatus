package public

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Match only known unmodified releases. The index size is a cheap prefilter.
// The digest covers sorted paths, a NUL and each file's SHA-256.
var liteThemeDigests = map[int64][]string{
	4203: {
		"1dfa740623a053d2c5142531fb3db7ba272f5a0fcca9ffbc9f12adaecc37024f", // Lite-theme v1.3.1
		"a7c15369c71184f6a16cccbdf64c43a7fe5325d4eb04fe42f34dabe63355019b", // Lite-theme v1.3.2
	},
	4260: {"4b04ebc6fa2548d9819c2a2a021d0916ef304293ccfa4fa4c0146b623645816e"}, // VanillaStatus 2.4.0
}

var adaptedTheme = sync.OnceValue(func() bool {
	index, _, ok := embeddedFileContent("bundledThemes/Lite-theme", "dist/index.html")
	return ok && strings.Contains(string(index), "vanillastatus-visibility") && embeddedThemeVersion("bundledThemes/Lite-theme") == "1.3.2"
})

var themeDigestCache struct {
	sync.Mutex
	stamp  string
	digest string
}

func themeDigest(root string) string {
	var names []string
	var stamp strings.Builder
	stamp.WriteString(root)
	err := filepath.WalkDir(root, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if entry.IsDir() {
			if name == ".lite" {
				return filepath.SkipDir
			}
			return nil
		}
		if name == "dist/manifest.json" {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fs.ErrInvalid
		}
		fmt.Fprintf(&stamp, "\x00%s:%d:%d", name, info.Size(), info.ModTime().UnixNano())
		names = append(names, name)
		return nil
	})
	if err != nil {
		return ""
	}
	themeDigestCache.Lock()
	defer themeDigestCache.Unlock()
	if themeDigestCache.stamp == stamp.String() {
		return themeDigestCache.digest
	}
	sum := sha256.New()
	for _, name := range names {
		file, err := os.Open(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			return ""
		}
		hash := sha256.New()
		_, err = io.Copy(hash, file)
		file.Close()
		if err != nil {
			return ""
		}
		sum.Write([]byte(name + "\x00"))
		sum.Write(hash.Sum(nil))
	}
	themeDigestCache.stamp = stamp.String()
	themeDigestCache.digest = fmt.Sprintf("%x", sum.Sum(nil))
	return themeDigestCache.digest
}

// Keep 1.3.1 on disk to preserve local edits. Stock installs use the bundled assets.
func shouldRefreshLiteTheme(embedded, installed string) bool {
	return installed != "1.3.1" && embedded != "" && themeVersionNewer(embedded, installed)
}

func useAdaptedTheme(themeID, relative string) bool {
	relative = filepath.ToSlash(filepath.Clean(relative))
	if themeID != DefaultTheme || !strings.HasPrefix(relative, "dist/") || relative == "dist/manifest.json" || !adaptedTheme() {
		return false
	}
	root := filepath.Join(DataDir, ThemesDir, themeID)
	info, err := os.Stat(filepath.Join(root, DistDir, IndexFile))
	if err != nil {
		return false
	}
	digests := liteThemeDigests[info.Size()]
	return len(digests) > 0 && slices.Contains(digests, themeDigest(root))
}

// Keep the framework's path checks, gzip negotiation and plain-file fallback.
func themeAsset(ctx context.Context, themeID, relative string, preferGzip bool) ([]byte, string, bool, bool, bool) {
	if useAdaptedTheme(themeID, relative) {
		return embeddedFileAssetWithContext(ctx, "bundledThemes/Lite-theme", relative, preferGzip)
	}
	return localThemeFileAssetWithContext(ctx, themeID, relative, preferGzip)
}
