package servicekit

import (
	"bytes"
	"embed"
	"encoding/xml"
	"fmt"
	"strings"
	"text/template"
	"time"
)

//go:embed systemd.service.tmpl launchd.plist.tmpl
var templateFS embed.FS

var templates = template.Must(template.New("").Funcs(template.FuncMap{
	"execPath":   systemdExecPath,
	"execArg":    systemdExecArg,
	"specifiers": systemdSpecifiers,
	"envAssign":  systemdEnv,
	"millis":     func(d time.Duration) int64 { return int64(ceil(d, time.Millisecond)) },
	"seconds":    func(d time.Duration) int64 { return int64(ceil(d, time.Second)) },
	"xml":        xmlText,
}).ParseFS(templateFS, "*.tmpl"))

// render runs a template on a service that check has passed.
func render(name string, s *Service) ([]byte, error) {
	var b bytes.Buffer
	if err := templates.ExecuteTemplate(&b, name, s); err != nil {
		return nil, fmt.Errorf("servicekit: rendering %s: %w", name, err)
	}
	return b.Bytes(), nil
}

// ceil is d in units, rounded up: a timeout rounded down to 0 would mean
// none.
func ceil(d, unit time.Duration) time.Duration {
	n := d / unit
	if d%unit != 0 {
		n++
	}
	return n
}

// systemdSpecifiers escapes systemd's %-specifiers, which it expands in
// nearly every setting: a literal % in a path would otherwise become %h or
// similar.
func systemdSpecifiers(v string) string { return strings.ReplaceAll(v, "%", "%%") }

// systemdQuote double-quotes v with the C-style escapes systemd's quoted
// strings take.
func systemdQuote(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	return `"` + v + `"`
}

// systemdExecPath is the ExecStart executable: quoted so a space doesn't
// split it. systemd expands $ only in the arguments after it.
func systemdExecPath(v string) string { return systemdQuote(systemdSpecifiers(v)) }

// systemdExecArg is an ExecStart argument, where $VAR is expanded, so a
// literal $ is doubled.
func systemdExecArg(v string) string {
	return systemdQuote(strings.ReplaceAll(systemdSpecifiers(v), "$", "$$"))
}

// systemdEnv is an Environment= assignment, which expands specifiers but
// not $.
func systemdEnv(e EnvVar) string { return systemdQuote(systemdSpecifiers(e.Name + "=" + e.Value)) }

func xmlText(v string) (string, error) {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(v)); err != nil {
		return "", err
	}
	return b.String(), nil
}

// shellQuote is v as one word for a POSIX shell, for a command the user is
// told to run.
func shellQuote(v string) string {
	if v != "" && strings.Trim(v, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._-+:@=,") == "" {
		return v
	}
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
}
