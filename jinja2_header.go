package modules

import (
	"fmt"
	"strconv"
	"strings"
)

// prepareTemplateSource strips an Ansible `#jinja2:` override header and
// applies the whitespace options it sets. Real Ansible parses the header
// before handing the source to Jinja2 (ansible-core 2.21
// _jinja_bits.JINJA2_OVERRIDE): the template must START with the header,
// the header line is consumed, and each comma-separated `key:value`
// entry is literal-evaluated and overlaid on the template environment.
//
// trim_blocks defaults to true and lstrip_blocks to false, matching the
// template action's own defaults. gonja has config fields for both, but
// the template package does not expose them; applying the equivalent
// source transformations here keeps the module self-contained.
func prepareTemplateSource(src string) (string, error) {
	trimBlocks := true
	lstripBlocks := false
	if strings.HasPrefix(src, "#jinja2:") {
		eol := strings.IndexByte(src, '\n')
		if eol < 0 {
			return "", fmt.Errorf("#jinja2 header has no trailing newline")
		}
		line := strings.TrimSuffix(src[len("#jinja2:"):eol], "\r")
		for _, pair := range strings.Split(line, ",") {
			pair = strings.TrimSpace(pair)
			if pair == "" {
				return "", fmt.Errorf("#jinja2 header contains an empty override")
			}
			key, val, ok := strings.Cut(pair, ":")
			if !ok {
				return "", fmt.Errorf("#jinja2 override %q is missing ':'", pair)
			}
			key = strings.TrimSpace(key)
			val = strings.TrimSpace(val)
			switch key {
			case "trim_blocks":
				b, err := strconv.ParseBool(val)
				if err != nil {
					return "", fmt.Errorf("#jinja2 override %s: %v", key, err)
				}
				trimBlocks = b
			case "lstrip_blocks":
				b, err := strconv.ParseBool(val)
				if err != nil {
					return "", fmt.Errorf("#jinja2 override %s: %v", key, err)
				}
				lstripBlocks = b
			default:
				return "", fmt.Errorf("#jinja2 override key %q is not supported", key)
			}
		}
		src = src[eol+1:]
	}
	return applyJinjaWhitespace(src, trimBlocks, lstripBlocks), nil
}

// applyJinjaWhitespace implements Jinja2's trim_blocks and lstrip_blocks
// for block (`{%`) and comment (`{#`) tags, leaving variable (`{{`) tags
// and raw block contents alone:
//
//   - trim_blocks removes the first newline after a block/comment tag;
//   - lstrip_blocks removes spaces/tabs between the start of a line and
//     a block/comment tag.
func applyJinjaWhitespace(src string, trimBlocks, lstripBlocks bool) string {
	if !trimBlocks && !lstripBlocks {
		return src
	}
	remove := make([]bool, len(src))
	raw := false
	for i := 0; i < len(src); {
		j, kind := nextJinjaOpen(src, i)
		if j < 0 {
			break
		}
		if kind == '{' { // variable {{ ... }}
			end := findTagClose(src, j+2, "}}", true)
			if end < 0 {
				break
			}
			i = end + 2
			continue
		}
		if kind == '#' { // comment {# ... #}
			end := strings.Index(src[j+2:], "#}")
			if end < 0 {
				break
			}
			end += j + 2
			if !raw {
				markJinjaWhitespace(src, j, end+2, src[j+2:end], trimBlocks, lstripBlocks, remove)
			}
			i = end + 2
			continue
		}
		// block tag {% ... %}
		end := findTagClose(src, j+2, "%}", true)
		if end < 0 {
			break
		}
		tag := strings.TrimSpace(src[j+2 : end])
		tag = strings.TrimSpace(strings.Trim(tag, "-+"))
		if raw {
			if tag == "endraw" {
				raw = false
				markJinjaWhitespace(src, j, end+2, src[j+2:end], trimBlocks, lstripBlocks, remove)
			}
		} else {
			if tag == "raw" {
				raw = true
			}
			markJinjaWhitespace(src, j, end+2, src[j+2:end], trimBlocks, lstripBlocks, remove)
		}
		i = end + 2
	}
	var b strings.Builder
	b.Grow(len(src))
	for i := range src {
		if !remove[i] {
			b.WriteByte(src[i])
		}
	}
	return b.String()
}

// nextJinjaOpen finds the next `{{`, `{%` or `{#` at or after start.
func nextJinjaOpen(src string, start int) (int, byte) {
	for i := start; i+1 < len(src); i++ {
		if src[i] == '{' {
			switch src[i+1] {
			case '{', '%', '#':
				return i, src[i+1]
			}
		}
	}
	return -1, 0
}

// findTagClose finds close outside string literals inside a tag body.
func findTagClose(src string, start int, close string, quotes bool) int {
	if !quotes {
		if k := strings.Index(src[start:], close); k >= 0 {
			return start + k
		}
		return -1
	}
	var quote byte
	for i := start; i < len(src); i++ {
		c := src[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if strings.HasPrefix(src[i:], close) {
			return i
		}
	}
	return -1
}

func markJinjaWhitespace(src string, open, after int, body string, trimBlocks, lstripBlocks bool, remove []bool) {
	if lstripBlocks && !strings.HasPrefix(body, "+") {
		k := open
		for k > 0 && (src[k-1] == ' ' || src[k-1] == '\t') {
			k--
		}
		if k == 0 || src[k-1] == '\n' || src[k-1] == '\r' {
			for p := k; p < open; p++ {
				remove[p] = true
			}
		}
	}
	if trimBlocks && !strings.HasSuffix(body, "+") && after < len(src) {
		if src[after] == '\n' {
			remove[after] = true
		} else if src[after] == '\r' && after+1 < len(src) && src[after+1] == '\n' {
			remove[after] = true
			remove[after+1] = true
		}
	}
}
