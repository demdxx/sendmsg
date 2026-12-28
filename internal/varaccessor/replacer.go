package varaccessor

import (
	"html/template"
	"regexp"
	"strings"

	"github.com/demdxx/gocast/v2"
)

// variable replacer with regex: {{ var.name.and.subname }}
var varReplacer = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

// ReplaceVars replaces variables in string
func ReplaceVars(s string, vars map[string]any) string {
	return ReplaceVarsWithRe(s, vars, varReplacer)
}

// ReplaceVarsHTML replaces variables in the HTML string and escapes their values.
// Values of the template.HTML type are inserted as is.
func ReplaceVarsHTML(s string, vars map[string]any) string {
	return replaceVars(s, vars, varReplacer, func(val any) string {
		if html, ok := val.(template.HTML); ok {
			return string(html)
		}
		return template.HTMLEscapeString(gocast.Str(val))
	})
}

// ReplaceVarsWithRe replaces variables in string with custom regexp
func ReplaceVarsWithRe(s string, vars map[string]any, re *regexp.Regexp) string {
	return replaceVars(s, vars, re, func(val any) string { return gocast.Str(val) })
}

func replaceVars(s string, vars map[string]any, re *regexp.Regexp, format func(any) string) string {
	varAccessor := New(vars)
	return re.ReplaceAllStringFunc(s, func(s string) string {
		submatch := re.FindStringSubmatch(s)
		key := ""
		if len(submatch) > 1 {
			key = submatch[1]
		} else {
			key = strings.TrimSpace(s[2 : len(s)-2])
		}
		val := varAccessor.Get(key)
		if val == nil {
			return s // keep the placeholder of the undefined variable
		}
		return format(val)
	})
}
