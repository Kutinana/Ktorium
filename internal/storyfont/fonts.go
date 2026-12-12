// Package storyfont reads the portable font choices shared by stage preview and H5 export.
package storyfont

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/go-text/typesetting/font"
)

const Filename = "ktory.fonts.json"

type Role string

const (
	Speaker Role = "speaker"
	Content Role = "content"
)

type Config struct {
	Speaker string `json:"speaker,omitempty"`
	Content string `json:"content,omitempty"`
}

func (c Config) Path(role Role) string {
	if role == Speaker {
		return c.Speaker
	}
	return c.Content
}

func ReadConfig(root *os.Root) (Config, error) {
	if root == nil {
		return Config{}, nil
	}
	data, err := root.ReadFile(Filename)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, nil
	}
	var config Config
	if err == nil {
		err = json.Unmarshal(data, &config)
	}
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", Filename, err)
	}
	return config, nil
}

// Set changes one role and leaves existing font assets available to the project.
func Set(root *os.Root, role Role, filename string) error {
	config, err := ReadConfig(root)
	if err != nil {
		return err
	}
	if filename != "" && !ValidPath(filename) {
		return fmt.Errorf("invalid font path %q", filename)
	}
	switch role {
	case Speaker:
		config.Speaker = filename
	case Content:
		config.Content = filename
	default:
		return fmt.Errorf("unknown font role %q", role)
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	return write(root, Filename, append(data, '\n'))
}

func supported(filename string) bool {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".ttf", ".otf":
		return true
	}
	return false
}

func ValidPath(filename string) bool {
	return strings.HasPrefix(filename, "fonts/") && path.Clean(filename) == filename &&
		filepath.IsLocal(filepath.FromSlash(filename)) && !strings.ContainsAny(filename, "\\:*?\"<>|") && supported(filename)
}

type Face struct {
	Family string
	Name   string
	Weight int
	Italic bool
}

// ReadFace accepts a single TrueType or OpenType face from a regular file.
func ReadFace(fsys fs.FS, filename string) (Face, []byte, error) {
	if !supported(filename) {
		return Face{}, nil, errors.New("expected a .ttf or .otf font")
	}
	info, err := fs.Stat(fsys, filename)
	if err != nil {
		return Face{}, nil, err
	}
	if !info.Mode().IsRegular() {
		return Face{}, nil, errors.New("font is not a regular file")
	}
	data, err := fs.ReadFile(fsys, filename)
	if err != nil {
		return Face{}, nil, err
	}
	if len(data) < 4 || (string(data[:4]) != "\x00\x01\x00\x00" && string(data[:4]) != "OTTO" && string(data[:4]) != "true") {
		return Face{}, nil, errors.New("expected a single TrueType or OpenType face")
	}
	parsed, err := font.ParseTTF(bytes.NewReader(data))
	if err != nil {
		return Face{}, nil, err
	}
	description := parsed.Font.Describe()
	weight := int(description.Aspect.Weight)
	if weight == 0 {
		weight = 400
	}
	face := Face{
		Family: fmt.Sprintf("KtoryCustomFont-%x", sha256.Sum256(data)),
		Name:   description.Family, Weight: min(max(weight, 100), 900),
		Italic: description.Aspect.Style == font.StyleItalic,
	}
	return face, data, nil
}

func Import(root *os.Root, source string, data []byte) (string, error) {
	base := strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune("\\:*?\"<>|", r) {
			return '_'
		}
		return r
	}, filepath.Base(source))
	digest := sha256.Sum256(data)
	name := fmt.Sprintf("fonts/%x-%s", digest[:8], base)
	if err := root.MkdirAll("fonts", 0755); err != nil {
		return "", err
	}
	existing, err := root.ReadFile(filepath.FromSlash(name))
	switch {
	case err == nil && bytes.Equal(existing, data):
	case err == nil:
		return "", fmt.Errorf("font already exists with different contents: %s", name)
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	default:
		if err := write(root, name, data); err != nil {
			return "", err
		}
	}
	if err := importLicense(root, source+".license.txt", name+".license.txt"); err != nil {
		return "", err
	}
	return name, nil
}

func importLicense(root *os.Root, source, filename string) error {
	info, err := os.Stat(source)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("font license is not a regular file: %s", source)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if _, err := root.Stat(filepath.FromSlash(filename)); errors.Is(err, fs.ErrNotExist) {
		return write(root, filename, data)
	} else {
		return err
	}
}

func write(root *os.Root, filename string, data []byte) error {
	file, err := os.CreateTemp(root.Name(), ".ktory-font-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = io.Copy(file, bytes.NewReader(data))
	if err = errors.Join(err, file.Chmod(0644), file.Close()); err != nil {
		return err
	}
	return root.Rename(filepath.Base(file.Name()), filepath.FromSlash(filename))
}
