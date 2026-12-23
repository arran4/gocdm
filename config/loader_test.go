package config

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

type configOpenFunc func(string) (fs.File, error)

func (open configOpenFunc) Open(path string) (fs.File, error) { return open(path) }

type configFaultFile struct {
	fs.File
	readErr, closeErr error
}

func (file configFaultFile) Read([]byte) (int, error) { return 0, file.readErr }
func (file configFaultFile) Close() error             { return file.closeErr }

func TestLoaderDoesNotHideSourceFailures(t *testing.T) {
	t.Parallel()
	denied := errors.New("source denied")
	closing := errors.New("close failed")
	for _, test := range []struct {
		name string
		open configOpenFunc
		want []error
	}{
		{"open", func(string) (fs.File, error) { return nil, denied }, []error{denied}},
		{"read and close", func(string) (fs.File, error) {
			return configFaultFile{readErr: denied, closeErr: closing}, nil
		}, []error{denied, closing}},
		{"missing while reading", func(string) (fs.File, error) {
			return configFaultFile{readErr: fs.ErrNotExist}, nil
		}, []error{fs.ErrNotExist}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := NewLoader(ConfigPaths{Home: "home", System: "system"}, test.open).Load("")
			for _, want := range test.want {
				if !errors.Is(err, want) {
					t.Fatalf("lost cause %v: %v", want, err)
				}
			}
			if !strings.Contains(err.Error(), ".gocdmrc") {
				t.Fatalf("missing source context: %v", err)
			}
		})
	}
}

func TestLoaderSystemIgnoresHome(t *testing.T) {
	t.Parallel()
	loader := NewLoader(ConfigPaths{Home: "launcher", XDGConfigHome: "xdg", System: "system"}, fstest.MapFS{
		"launcher/.cdmrc": {Data: []byte("countfrom=99")},
		"system":          {Data: []byte("countfrom=5")},
	})
	cfg, err := loader.LoadSystem("")
	if err != nil || cfg.CountFrom != 5 {
		t.Fatalf("system configuration: %+v, %v", cfg, err)
	}
	_, err = loader.Load("missing-explicit")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("explicit missing source must fail: %v", err)
	}
}
