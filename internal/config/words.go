package config

// Words for a configuration or secret file a loader could not use (§17.1).
// A loader's error keeps its fixed text, which names neither the file nor
// the reason, so control and the worker log and print it as before. An
// operator command prints Words instead: it names the flag or the setting
// that names the file and says what is wrong with the file. Neither prints
// the file's path, anything the file holds or a library's error text.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"reflect"
	"strconv"
	"strings"
	"syscall"
)

type fileStep int

const (
	stepOpen     fileStep = iota // the file could not be opened or read
	stepDecode                   // its first JSON value could not be decoded
	stepTrailing                 // something follows its JSON object
	stepEmpty                    // a secret file holds nothing
)

// FileError is a configuration or secret file a loader could not use. Its
// Error is the loader's fixed text. It has no Unwrap: what went wrong stays
// inside, for Words.
type FileError struct {
	text    string
	kind    string // "configuration", "policies configuration", "secret", ...
	setting string // the setting that names the file
	flag    string // the flag that names the file instead, such as -config
	step    fileStep
	cause   error
	limit   int64 // the most bytes the loader reads; 0 for no limit
	larger  bool  // the file is larger than limit
	blank   bool  // an empty secret file holds spaces or line breaks
}

func (e *FileError) Error() string { return e.text }

// Setting is the setting that names the file, or "" for the file named by
// -config. Like SettingError's, it is safe to log.
func (e *FileError) Setting() string { return e.setting }

// NamedBy returns err with its file failure said to name the file by flag,
// for a command that took the file from flag in place of its setting. Its
// Error text stays the same.
func NamedBy(err error, flag string) error {
	switch x := err.(type) {
	case *FileError:
		c := *x
		c.flag = flag
		return &c
	case *SettingError:
		if f, ok := x.Err.(*FileError); ok {
			c := *f
			c.flag = flag
			return &SettingError{Name: x.Name, Err: &c}
		}
	}
	return err
}

// fileFailed is the FileError for a failed step. f, when not nil, is the
// open file, so a decode that failed can say the file is over limit.
func fileFailed(text, kind, setting string, step fileStep, cause error, f *os.File, limit int64) *FileError {
	e := &FileError{text: text, kind: kind, setting: setting, step: step, cause: cause, limit: limit}
	if f != nil && limit > 0 {
		if st, err := f.Stat(); err == nil && st.Size() > limit {
			e.larger = true
		}
	}
	return e
}

// by sets the flag that names the file.
func (e *FileError) by(flag string) *FileError {
	e.flag = flag
	return e
}

// Words returns err's text with each configuration or secret file failure
// in it said in words.
func Words(err error) string {
	if err == nil {
		return ""
	}
	return WordsIn(err.Error(), err)
}

// WordsIn is Words for text that another package's words already rewrote
// from err, such as netbird.Words(err).
func WordsIn(text string, err error) string {
	for _, r := range fileFailures(err) {
		text = strings.Replace(text, r[0], r[1], 1)
	}
	return text
}

// fileFailures pairs the text of each file failure in err's tree with its
// words. A SettingError that only names the file's own setting is said once.
func fileFailures(err error) [][2]string {
	var out [][2]string
	var walk func(error)
	walk = func(err error) {
		switch x := err.(type) {
		case *FileError:
			out = append(out, [2]string{x.text, x.words()})
		case *SettingError:
			if f, ok := x.Err.(*FileError); ok && f.setting == x.Name {
				out = append(out, [2]string{x.Error(), f.words()})
				return
			}
			walk(x.Err)
		case interface{ Unwrap() []error }:
			for _, e := range x.Unwrap() {
				walk(e)
			}
		case interface{ Unwrap() error }:
			walk(x.Unwrap())
		}
	}
	walk(err)
	return out
}

func (e *FileError) words() string {
	verb := "cannot use"
	switch {
	case e.kind == "secret":
		verb = "cannot read"
	case e.step == stepOpen:
		verb = "cannot open"
	}
	file := "a " + e.kind + " file"
	switch {
	case e.flag != "":
		file = "the " + e.kind + " file named by " + e.flag
	case e.setting != "":
		file = "the " + e.kind + " file named in " + e.setting
	}
	return verb + " " + file + ": " + e.reason()
}

func (e *FileError) reason() string {
	switch {
	case e.step == stepEmpty && e.blank:
		return "it holds only spaces and line breaks"
	case e.step == stepEmpty:
		return "it is empty"
	case isRead(e.cause), e.step == stepOpen:
		return readWords(e.cause)
	case e.larger:
		return "it is larger than " + sizeWords(e.limit) + ", the most this file may hold"
	case e.step == stepTrailing:
		return "something follows its JSON object; the file must hold that one object and nothing after it"
	}
	return decodeWords(e.cause)
}

// isRead is an error from opening or reading a file, as opposed to one about
// what the file holds.
func isRead(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe)
}

// readWords says why a file could not be opened or read.
func readWords(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "there is no file there"
	case errors.Is(err, fs.ErrPermission):
		return "this user may not read it"
	case errors.Is(err, syscall.EISDIR):
		return "it is a directory, not a file"
	case errors.Is(err, syscall.ENOTDIR):
		return "part of its path is a file, not a directory"
	}
	return "it cannot be read"
}

func sizeWords(n int64) string {
	if n == 1<<20 {
		return "1 MiB"
	}
	return fmt.Sprintf("%d bytes", n)
}

// decodeWords says why a file's JSON could not be decoded.
func decodeWords(err error) string {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case errors.Is(err, io.EOF):
		return "it is empty"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "it ends before its JSON object does"
	case errors.As(err, &syntax):
		return fmt.Sprintf("it is not valid JSON (at byte %d)", syntax.Offset)
	case errors.As(err, &typ):
		if typ.Field == "" {
			return "it must hold one JSON object"
		}
		return fmt.Sprintf("%s must be %s, not %s", typ.Field, kindWords(typ.Type), valueWords(typ.Value))
	case err != nil:
		if _, field, ok := strings.Cut(err.Error(), "unknown field "); ok {
			if name, err := strconv.Unquote(field); err == nil && settingName(name) {
				return "it names a setting this file does not take (" + field + ")"
			}
			return "it names a setting this file does not take"
		}
	}
	return "it does not hold the settings this file takes"
}

// settingName is a name shaped like this file's own settings, such as a
// misspelled one. Words names it; any other name could be something the file
// holds by mistake, such as a URL, so Words leaves it out.
func settingName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r == '_':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// kindWords names the kind of JSON value a setting takes.
func kindWords(t reflect.Type) string {
	if t == nil {
		return "another kind of value"
	}
	switch t.Kind() {
	case reflect.Pointer:
		return kindWords(t.Elem())
	case reflect.String:
		return "text in quotes"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "a whole number"
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "a whole number of 0 or more"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Bool:
		return "true or false"
	case reflect.Slice, reflect.Array:
		return "a list"
	case reflect.Struct, reflect.Map:
		return "an object"
	}
	return "another kind of value"
}

// valueWords names the kind of JSON value the file holds instead, never the
// value itself.
func valueWords(v string) string {
	switch {
	case v == "string":
		return "text"
	case v == "number", strings.HasPrefix(v, "number "):
		return "a number"
	case v == "bool":
		return "true or false"
	case v == "array":
		return "a list"
	case v == "object":
		return "an object"
	}
	return "another kind of value"
}
