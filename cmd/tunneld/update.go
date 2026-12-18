package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	goversion "go/version"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var version, commit, date = "dev", "unknown", "unknown"

const releases = "https://github.com/KurtPreston/tunneld/releases"

var tagPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
var client = &http.Client{Timeout: time.Minute}

type checkResult int

func (c checkResult) Error() string { return fmt.Sprintf("update check status %d", c) }

func latest() (string, error) {
	resp, err := client.Head(releases + "/latest")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("latest release: %s", resp.Status)
	}
	tag := filepath.Base(resp.Request.URL.Path)
	if !tagPattern.MatchString(tag) {
		return "", fmt.Errorf("no stable release found: %s", tag)
	}
	return tag, nil
}

func check(current, target string, pinned bool) checkResult {
	if !pinned && !tagPattern.MatchString(current) {
		return 2
	}
	if current == target || (!pinned && goversion.Compare("go"+current[1:], "go"+target[1:]) > 0) {
		return 1
	}
	return 0
}

func (a app) update(args []string) error {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	only := flags.Bool("check", false, "check without installing")
	tag := flags.String("version", "", "install an exact release")
	if err := flags.Parse(args); err != nil {
		return err
	} else if flags.NArg() != 0 {
		return errors.New(usage)
	}
	pinned := *tag != ""
	if pinned && !tagPattern.MatchString(*tag) {
		return errors.New("expected --version vX.Y.Z")
	}
	if !pinned {
		if !tagPattern.MatchString(version) {
			if *only {
				fmt.Println("development build")
				return checkResult(2)
			}
			return errors.New("development build: specify --version vX.Y.Z")
		}
		latestTag, err := latest()
		if err != nil {
			return err
		}
		*tag = latestTag
	}
	result := check(version, *tag, pinned)
	if result == 1 {
		fmt.Println(version, "is current")
	} else {
		fmt.Println(version, "->", *tag)
	}
	if *only {
		return result
	} else if result != 0 {
		return nil
	}
	path, err := os.Executable()
	if err != nil {
		return err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if err := installRelease(path, releases+"/download/"+*tag); err != nil {
		return err
	}
	return a.restartActive()
}

func (a app) restartActive() error {
	fs, err := a.read()
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	var failures []error
	for _, f := range fs {
		if seen[f.Host] {
			continue
		}
		seen[f.Host] = true
		s, err := a.service(f.Host)
		if err != nil {
			return err
		}
		if s.active() {
			if err := s.restart(); err != nil {
				failures = append(failures, fmt.Errorf("updated but failed to restart %s: %w", f.Host, err))
			}
		}
	}
	return errors.Join(failures...)
}

func download(url string) ([]byte, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

func archiveName() string { return "tunneld_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz" }

func installRelease(path, base string) error {
	name := archiveName()
	checks, err := download(base + "/checksums.txt")
	if err != nil {
		return err
	}
	archive, err := download(base + "/" + name)
	if err != nil {
		return err
	}
	expected := fmt.Sprintf("%x  %s", sha256.Sum256(archive), name)
	if !strings.Contains("\n"+string(checks)+"\n", "\n"+expected+"\n") {
		return errors.New("release checksum missing or incorrect")
	}

	gzipReader, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	defer gzipReader.Close()
	reader := tar.NewReader(gzipReader)
	for {
		header, err := reader.Next()
		if err != nil {
			return fmt.Errorf("reading release binary: %w", err)
		}
		if header.Name != "tunneld" {
			continue
		}
		if header.Typeflag != tar.TypeReg || header.Size < 1 || header.Size > 128<<20 {
			return errors.New("invalid release binary")
		}
		return replace(path, reader)
	}
}

func replace(path string, src io.Reader) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".tunneld-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = io.Copy(file, src)
	if err == nil {
		err = file.Chmod(0755)
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
