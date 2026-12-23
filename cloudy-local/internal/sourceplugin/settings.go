package plugin

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// maxSettingFile is how much of a file a plugin is handed: what a script or
// a list of sources takes, with room to spare.
const (
	maxSettingFile = 4 << 20
	settingTimeout = 30 * time.Second
)

// What a file picked for a setting can't be.
var (
	ErrFileTooBig  = errors.New("the file is over 4 MB")
	ErrFileNotText = errors.New("the file isn't text")
)

// SettingFile is a file the listener picked, as setSetting gets it.
type SettingFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// SetFile hands the file at path to the plugin's setSetting, which keeps what
// it needs of it. The setting itself is the file's name, for the listener to
// see: the plugin never learns where it was. With no setSetting, or one that
// fails, nothing would have the file, so that's an error, unlike a value's.
func (p *Plugin) SetFile(key, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSettingFile+1))
	if err != nil {
		return err
	}
	if len(b) > maxSettingFile {
		return ErrFileTooBig
	}
	text := strings.TrimPrefix(string(b), "\ufeff")
	if !utf8.ValidString(text) {
		return ErrFileNotText
	}
	name := filepath.Base(path)
	ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
	defer cancel()
	if err := p.callContext(ctx, "setSetting", args{"key": key, "value": name, "file": SettingFile{name, text}}, nil); err != nil {
		if rejected, ok := err.(settingRejection); ok {
			return rejected.error
		}
		return err
	}
	return p.keepSetting(key, name)
}

// Act does what an action among the settings is for, through the plugin's
// action export, and answers what it has to say of it, if anything.
func (p *Plugin) Act(ctx context.Context, key string) (string, error) {
	said, err := result[any](ctx, p, "action", args{"key": key})
	if err != nil {
		return "", err
	}
	text, _ := said.(string)
	return text, nil
}
