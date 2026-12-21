// Command package builds an Ultrakey artifact for the current OS, or for the
// GOOS/GOARCH named by ULTRAKEY_TARGET (for example linux/arm64).
// It performs no signing unless the release-only environment variables are set.
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "package:", err)
		os.Exit(1)
	}
}

var safeVersion = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)

// target is the platform an artifact is built for.
type target struct{ os, arch string }

// parseTarget reads ULTRAKEY_TARGET ("os/arch"); empty means the host.
// macOS needs cgo, so a darwin target builds only on a macOS host.
func parseTarget(s string) (target, error) {
	if s == "" {
		return target{runtime.GOOS, runtime.GOARCH}, nil
	}
	goos, goarch, ok := strings.Cut(s, "/")
	if !ok || goos == "" || goarch == "" {
		return target{}, fmt.Errorf("ULTRAKEY_TARGET %q is not os/arch", s)
	}
	if goos == "darwin" && runtime.GOOS != "darwin" {
		return target{}, fmt.Errorf("darwin targets build only on macOS")
	}
	return target{goos, goarch}, nil
}

func run() error {
	version := os.Getenv("ULTRAKEY_VERSION")
	if version == "" {
		version = "dev"
	}
	if !safeVersion.MatchString(version) {
		return fmt.Errorf("ULTRAKEY_VERSION %q contains unsupported characters", version)
	}
	if _, err := os.Stat("go.mod"); err != nil {
		return fmt.Errorf("run from the repository root: %w", err)
	}
	t, err := parseTarget(os.Getenv("ULTRAKEY_TARGET"))
	if err != nil {
		return err
	}
	if err := os.MkdirAll("dist", 0o755); err != nil {
		return err
	}

	switch t.os {
	case "darwin":
		return packageDarwin(t, version)
	case "windows":
		return packageWindows(t, version)
	case "linux":
		return packageLinux(t, version)
	default:
		return fmt.Errorf("no packager for %s", t.os)
	}
}

func goBuild(t target, out, version string) error {
	args := []string{"build", "-trimpath", "-ldflags", "-X main.version=" + version, "-o", out, "./cmd/ultrakey"}
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "GOOS="+t.os, "GOARCH="+t.arch)
	if t.os != "darwin" {
		// Windows and Linux builds are pure Go, which also lets them cross-compile.
		cmd.Env = append(cmd.Env, "CGO_ENABLED=0")
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build: %w", err)
	}
	return nil
}

func runCmd(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func packageDarwin(t target, version string) error {
	app := filepath.Join("dist", "Ultrakey.app")
	contents := filepath.Join(app, "Contents")
	macOS := filepath.Join(contents, "MacOS")
	resources := filepath.Join(contents, "Resources")
	_ = os.RemoveAll(app)
	for _, dir := range []string{macOS, resources} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	bin := filepath.Join(macOS, "ultrakey")
	if err := goBuild(t, bin, version); err != nil {
		return err
	}

	info, err := os.ReadFile(filepath.Join("packaging", "macos", "Info.plist"))
	if err != nil {
		return err
	}
	bundleID := os.Getenv("ULTRAKEY_BUNDLE_ID")
	if bundleID == "" {
		bundleID = "dev.ultrakey.preview"
	}
	plist := strings.ReplaceAll(string(info), "{{VERSION}}", version)
	plist = strings.ReplaceAll(plist, "{{BUNDLE_ID}}", bundleID)
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
		return err
	}
	_ = copyFile(filepath.Join(resources, "THIRD_PARTY_NOTICES.md"), "THIRD_PARTY_NOTICES.md")
	_ = os.MkdirAll(filepath.Join(resources, "licenses"), 0o755)
	for _, name := range []string{"fyne-systray-LICENSE", "godbus-dbus-LICENSE", "golang-x-sys-LICENSE"} {
		_ = copyFile(filepath.Join(resources, "licenses", name), filepath.Join("third_party", "licenses", name))
	}
	_ = makeICNS("assets/icon_512.png", filepath.Join(resources, "AppIcon.icns"))

	identity := os.Getenv("MACOS_SIGN_IDENTITY")
	if identity != "" {
		if err := runCmd("codesign", "--force", "--timestamp", "--options", "runtime", "--sign", identity, app); err != nil {
			return err
		}
	} else if os.Getenv("MACOS_ADHOC_SIGN") == "1" {
		// Ad-hoc signatures normally derive a cdhash-only designated
		// requirement, so every dev rebuild invalidates TCC permissions.
		// Use a stable identifier requirement for local dev builds only;
		// release builds with a real identity keep the default certificate
		// anchored requirement.
		requirement := fmt.Sprintf("=designated => identifier %q", bundleID)
		if err := runCmd("codesign", "--force", "--sign", "-", "--requirements", requirement, app); err != nil {
			return err
		}
	} else {
		fmt.Fprintln(os.Stderr, "package: note: unsigned app bundle (set MACOS_SIGN_IDENTITY in a release job)")
	}

	zipPath := filepath.Join("dist", fmt.Sprintf("ultrakey-%s-darwin-%s.zip", version, t.arch))
	if profile := os.Getenv("MACOS_NOTARY_PROFILE"); profile != "" {
		preZip := filepath.Join("dist", "notarize.zip")
		_ = os.Remove(preZip)
		if err := zipDarwin(app, preZip); err != nil {
			return err
		}
		if err := runCmd("xcrun", "notarytool", "submit", preZip, "--keychain-profile", profile, "--wait"); err != nil {
			return err
		}
		_ = os.Remove(preZip)
		if err := runCmd("xcrun", "stapler", "staple", app); err != nil {
			return err
		}
	}
	_ = os.Remove(zipPath)
	if err := zipDarwin(app, zipPath); err != nil {
		return err
	}
	fmt.Println(zipPath)
	return nil
}

func makeICNS(sourcePNG, dst string) error {
	if _, err := exec.LookPath("iconutil"); err != nil {
		return err
	}
	if _, err := exec.LookPath("sips"); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "ultrakey-iconset-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	set := filepath.Join(tmp, "AppIcon.iconset")
	if err := os.MkdirAll(set, 0o755); err != nil {
		return err
	}
	sizes := []struct {
		name string
		px   int
	}{
		{"icon_16x16.png", 16},
		{"icon_16x16@2x.png", 32},
		{"icon_32x32.png", 32},
		{"icon_32x32@2x.png", 64},
		{"icon_128x128.png", 128},
		{"icon_128x128@2x.png", 256},
		{"icon_256x256.png", 256},
		{"icon_256x256@2x.png", 512},
		{"icon_512x512.png", 512},
		{"icon_512x512@2x.png", 1024},
	}
	for _, s := range sizes {
		out := filepath.Join(set, s.name)
		cmd := exec.Command("sips", "-z", fmt.Sprint(s.px), fmt.Sprint(s.px), sourcePNG, "--out", out)
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("sips %s: %w: %s", s.name, err, output)
		}
	}
	cmd := exec.Command("iconutil", "-c", "icns", set, "-o", dst)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("iconutil: %w: %s", err, output)
	}
	return nil
}

func zipDarwin(app, zipPath string) error {
	if ditto, err := exec.LookPath("ditto"); err == nil {
		return runCmd(ditto, "-c", "-k", "--sequesterRsrc", "--keepParent", app, zipPath)
	}
	return zipTree(zipPath, "Ultrakey.app", app)
}

func packageWindows(t target, version string) error {
	exe := filepath.Join("dist", "ultrakey.exe")
	if err := goBuild(t, exe, version); err != nil {
		return err
	}
	if pfx := os.Getenv("WINDOWS_SIGN_PFX"); pfx != "" {
		tool := os.Getenv("WINDOWS_SIGNTOOL")
		if tool == "" {
			tool = "signtool"
		}
		args := []string{
			"sign", "/fd", "SHA256", "/f", pfx,
			"/p", os.Getenv("WINDOWS_SIGN_PASSWORD"),
			"/tr", "http://timestamp.digicert.com", "/td", "SHA256", exe,
		}
		if err := runCmd(tool, args...); err != nil {
			return err
		}
	}
	zipPath := filepath.Join("dist", fmt.Sprintf("ultrakey-%s-windows-%s.zip", version, t.arch))
	_ = os.Remove(zipPath)
	files := map[string]string{
		"ultrakey.exe":                  exe,
		"README-install.txt":            filepath.Join("packaging", "windows", "README-install.txt"),
		"LICENSE":                       "LICENSE",
		"THIRD_PARTY_NOTICES.md":        "THIRD_PARTY_NOTICES.md",
		"licenses/fyne-systray-LICENSE": filepath.Join("third_party", "licenses", "fyne-systray-LICENSE"),
		"licenses/godbus-dbus-LICENSE":  filepath.Join("third_party", "licenses", "godbus-dbus-LICENSE"),
		"licenses/golang-x-sys-LICENSE": filepath.Join("third_party", "licenses", "golang-x-sys-LICENSE"),
	}
	if err := zipFiles(zipPath, files); err != nil {
		return err
	}
	fmt.Println(zipPath)
	return nil
}

func packageLinux(t target, version string) error {
	bin := filepath.Join("dist", "ultrakey")
	if err := goBuild(t, bin, version); err != nil {
		return err
	}
	tarPath := filepath.Join("dist", fmt.Sprintf("ultrakey-%s-linux-%s.tar.gz", version, t.arch))
	_ = os.Remove(tarPath)
	out, err := os.Create(tarPath)
	if err != nil {
		return err
	}
	defer out.Close()
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	now := time.Now()
	entries := []struct {
		name string
		path string
		mode int64
	}{
		{"ultrakey", bin, 0o755},
		{"LICENSE", "LICENSE", 0o644},
		{"THIRD_PARTY_NOTICES.md", "THIRD_PARTY_NOTICES.md", 0o644},
		{"licenses/fyne-systray-LICENSE", filepath.Join("third_party", "licenses", "fyne-systray-LICENSE"), 0o644},
		{"licenses/godbus-dbus-LICENSE", filepath.Join("third_party", "licenses", "godbus-dbus-LICENSE"), 0o644},
		{"licenses/golang-x-sys-LICENSE", filepath.Join("third_party", "licenses", "golang-x-sys-LICENSE"), 0o644},
		{"README.md", "README.md", 0o644},
		{"README-linux.txt", filepath.Join("packaging", "linux", "README-linux.txt"), 0o644},
		{"ultrakey.desktop", filepath.Join("packaging", "linux", "ultrakey.desktop"), 0o644},
		{"99-ultrakey-input.rules.example", filepath.Join("packaging", "linux", "99-ultrakey-input.rules.example"), 0o644},
	}
	for _, e := range entries {
		if err := addTarFile(tw, e.name, e.path, e.mode, now); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	fmt.Println(tarPath)
	return nil
}

func copyFile(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func addTarFile(tw *tar.Writer, name, path string, mode int64, modTime time.Time) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	hdr := &tar.Header{
		Name:    name,
		Mode:    mode,
		Size:    info.Size(),
		ModTime: modTime,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(tw, f)
	return err
}

func zipFiles(zipPath string, files map[string]string) error {
	out, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	for name, path := range files {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if info.IsDir() {
			continue
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(name)
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, f)
		_ = f.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return out.Close()
}

func zipTree(zipPath, zipBase, srcDir string) error {
	out, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	err = filepath.WalkDir(srcDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		name := zipBase
		if rel != "." {
			name = zipBase + "/" + filepath.ToSlash(rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel == "." {
				return nil
			}
			hdr, err := zip.FileInfoHeader(info)
			if err != nil {
				return err
			}
			hdr.Name = name + "/"
			hdr.Method = zip.Store
			_, err = zw.CreateHeader(hdr)
			return err
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = name
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, f)
		_ = f.Close()
		return copyErr
	})
	if err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return out.Close()
}
