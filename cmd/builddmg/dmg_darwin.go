//go:build darwin

package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	finderHasCustomIcon = 0x0400
	finderIsInvisible   = 0x4000
)

var dmgFilesystems = []string{"HFS+", "APFS"}

func buildDMG(opts options) error {
	appPath, err := filepath.Abs(opts.appPath)
	if err != nil {
		return fmt.Errorf("resolve app path: %w", err)
	}
	outPath, err := filepath.Abs(opts.outPath)
	if err != nil {
		return fmt.Errorf("resolve output path: %w", err)
	}
	if info, err := os.Stat(appPath); err != nil || !info.IsDir() {
		return fmt.Errorf("app bundle not found at %s", appPath)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	work, err := os.MkdirTemp(filepath.Dir(outPath), ".dmg-")
	if err != nil {
		return fmt.Errorf("create temp workspace: %w", err)
	}
	defer func() { _ = os.RemoveAll(work) }()

	src := filepath.Join(work, "src")
	if err := os.Mkdir(src, 0o755); err != nil {
		return fmt.Errorf("create staging dir: %w", err)
	}

	appName := filepath.Base(appPath)
	if err := runCmd("ditto", "--noclone", appPath, filepath.Join(src, appName)); err != nil {
		return fmt.Errorf("copy app bundle: %w", err)
	}
	if err := os.Symlink("/Applications", filepath.Join(src, "Applications")); err != nil {
		return fmt.Errorf("create Applications symlink: %w", err)
	}

	hasVolumeIcon := false
	if iconSrc := findAppIcon(appPath); iconSrc != "" {
		if err := copyFile(iconSrc, filepath.Join(src, ".VolumeIcon.icns")); err != nil {
			return fmt.Errorf("copy volume icon: %w", err)
		}
		hasVolumeIcon = true
	}

	bgFileName := ""
	if opts.bgPath != "" {
		bgDir := filepath.Join(src, ".background")
		if err := os.Mkdir(bgDir, 0o755); err != nil {
			return fmt.Errorf("create .background dir: %w", err)
		}
		if opts.bg2xPath != "" {
			bgFileName = "background.tiff"
			dst := filepath.Join(bgDir, bgFileName)
			if err := runCmd("tiffutil", "-cathidpicheck", opts.bgPath, opts.bg2xPath, "-out", dst); err != nil {
				return fmt.Errorf("build HiDPI TIFF background: %w", err)
			}
		} else {
			bgFileName = "background" + filepath.Ext(opts.bgPath)
			if err := copyFile(opts.bgPath, filepath.Join(bgDir, bgFileName)); err != nil {
				return fmt.Errorf("copy background image: %w", err)
			}
		}
	}

	// Reserve space for the 16 KiB .DS_Store inside the writable image before
	// hdiutil sizes the volume.
	if err := writeDSStore(filepath.Join(src, ".DS_Store"), appName, nil); err != nil {
		return fmt.Errorf("write placeholder .DS_Store: %w", err)
	}

	rw := filepath.Join(work, "rw.dmg")
	if err := createWritableDMG(opts.title, src, rw); err != nil {
		return fmt.Errorf("create writable DMG: %w", err)
	}

	mnt := filepath.Join(work, "mnt")
	if err := os.Mkdir(mnt, 0o755); err != nil {
		return fmt.Errorf("create mount point: %w", err)
	}
	disk, err := hdiutilAttach("-readwrite", "-noverify", "-noautoopen", "-nobrowse", "-mountpoint", mnt, rw)
	if err != nil {
		return fmt.Errorf("attach writable DMG: %w", err)
	}
	attached := true
	defer func() {
		if attached {
			_ = exec.Command("hdiutil", "detach", "-force", disk).Run()
		}
	}()

	var bgAlias []byte
	if bgFileName != "" {
		bgDirPath := filepath.Join(mnt, ".background")
		bgFullPath := filepath.Join(bgDirPath, bgFileName)
		_ = setFinderFlags(bgDirPath, finderIsInvisible)

		volIno, volCreated, err := statMeta(mnt)
		if err != nil {
			return fmt.Errorf("stat mounted volume: %w", err)
		}
		_ = volIno
		dirIno, _, err := statMeta(bgDirPath)
		if err != nil {
			return fmt.Errorf("stat .background dir: %w", err)
		}
		fileIno, fileCreated, err := statMeta(bgFullPath)
		if err != nil {
			return fmt.Errorf("stat background image: %w", err)
		}

		bgAlias = encodeAliasV2(aliasParams{
			volumeName:       opts.title,
			volumeCreated:    volCreated,
			parentDirName:    ".background",
			parentDirCNID:    dirIno,
			fileName:         bgFileName,
			fileCNID:         fileIno,
			fileCreated:      fileCreated,
			posixRelPath:     ".background/" + bgFileName,
			volumeMountPoint: "/Volumes/" + opts.title,
		})
	}

	if err := writeDSStore(filepath.Join(mnt, ".DS_Store"), appName, bgAlias); err != nil {
		return fmt.Errorf("write final .DS_Store: %w", err)
	}

	if hasVolumeIcon {
		if err := setFinderFlags(mnt, finderHasCustomIcon); err != nil {
			return fmt.Errorf("set custom volume icon flag: %w", err)
		}
	}

	_ = os.RemoveAll(filepath.Join(mnt, ".fseventsd"))
	_ = os.RemoveAll(filepath.Join(mnt, ".Trashes"))

	if err := hdiutilRetrying("detach", disk); err != nil {
		return fmt.Errorf("detach writable DMG: %w", err)
	}
	attached = false

	_ = os.Remove(outPath)
	if err := convertDMG(rw, outPath); err != nil {
		return fmt.Errorf("compress DMG: %w", err)
	}

	if opts.signID != "" && opts.signID != "-" {
		if err := runCmd("codesign", "--force", "--timestamp", "--sign", opts.signID, outPath); err != nil {
			return fmt.Errorf("codesign DMG: %w", err)
		}
	}

	return nil
}

func statMeta(path string) (uint32, time.Time, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, time.Time{}, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, info.ModTime(), nil
	}
	created := time.Unix(st.Birthtimespec.Sec, st.Birthtimespec.Nsec)
	if created.Unix() <= 0 {
		created = info.ModTime()
	}
	return uint32(st.Ino), created, nil
}

func findAppIcon(appPath string) string {
	resDir := filepath.Join(appPath, "Contents", "Resources")
	preferred := filepath.Join(resDir, "AppIcon.icns")
	if _, err := os.Stat(preferred); err == nil {
		return preferred
	}
	entries, err := os.ReadDir(resDir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".icns") {
			return filepath.Join(resDir, e.Name())
		}
	}
	return ""
}

func createWritableDMG(volume, src, out string) error {
	var errs []error
	for _, fs := range dmgFilesystems {
		args := []string{"create", "-ov", "-volname", volume, "-srcfolder", src, "-fs", fs}
		if fs == "HFS+" {
			args = append(args, "-fsargs", "-c c=64,a=16,e=16")
		}
		args = append(args, "-format", "UDRW", out)
		err := hdiutilRetrying(args...)
		if err == nil {
			return nil
		}
		errs = append(errs, fmt.Errorf("on %s: %w", fs, err))
		if hdiutilBusy(err) {
			break
		}
	}
	return errors.Join(errs...)
}

func convertDMG(rw, out string) error {
	if exec.Command("diskutil", "image", "create", "from", "-h").Run() == nil {
		return runCmd("diskutil", "image", "create", "from", "--format", "ULMO", rw, out)
	}
	return runCmd("hdiutil", "convert", rw, "-format", "ULMO", "-ov", "-o", out)
}

func hdiutilAttach(args ...string) (string, error) {
	cmd := exec.Command("hdiutil", append([]string{"attach"}, args...)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("hdiutil attach: %w\n%s", err, strings.TrimSpace(stderr.String()))
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if fields := strings.Fields(line); len(fields) > 0 && strings.HasPrefix(fields[0], "/dev/disk") {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("hdiutil attach returned no device:\n%s", strings.TrimSpace(string(out)))
}

func hdiutilRetrying(args ...string) error {
	var first, err error
	for i := range 5 {
		if err = runCmd("hdiutil", args...); err == nil {
			return nil
		}
		if first == nil {
			first = err
		}
		if !hdiutilBusy(err) {
			break
		}
		if i < 4 {
			time.Sleep(time.Duration(2<<i) * time.Second)
		}
	}
	if !errors.Is(err, first) {
		return fmt.Errorf("%w (first attempt: %w)", err, first)
	}
	return err
}

func hdiutilBusy(err error) bool {
	return err != nil && strings.Contains(err.Error(), "Resource busy")
}

func setFinderFlags(path string, flags uint16) error {
	var info [32]byte
	info[8], info[9] = byte(flags>>8), byte(flags)
	return runCmd("/usr/bin/xattr", "-wx", "com.apple.FinderInfo", hex.EncodeToString(info[:]), path)
}

func runCmd(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
