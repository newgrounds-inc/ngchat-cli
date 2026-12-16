// Command gen writes internal/protocol/protocol_gen.go from the JSON
// Schema spec in the upstream ngchat checkout, invoked by the
// //go:generate directive in internal/protocol/doc.go (ADR 0010). Like
// internal/complete/gen it never talks to the network and never guesses
// a checkout path: NGCHAT_UPSTREAM must point at one.
//
// It is a purpose-built walker, not a general JSON Schema generator. The
// spec uses a small subset (objects, arrays, scalars, const, oneOf by a
// name discriminator), and any keyword outside that subset fails the run,
// so a spec that grows a feature this walker cannot express is caught
// here instead of being half-translated.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/format"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// upstreamEnvVar names the checkout gen reads from.
const upstreamEnvVar = "NGCHAT_UPSTREAM"

// specPath is the spec's path relative to the checkout root.
const specPath = "src/shared/protocol/protocol.schema.json"

// outFile is the generated file, relative to the package directory go
// generate runs the directive in.
const outFile = "protocol_gen.go"

// commentWidth is where generated comments wrap, so they stay inside the
// repo's 78-column comment convention once indented by a tab.
const commentWidth = 72

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run reads the spec, renders the source in memory, and only then writes
// it, so a failure at any step leaves the committed file untouched.
func run() error {
	if _, err := os.Stat("doc.go"); err != nil {
		return fmt.Errorf(
			"run this via \"go generate ./internal/protocol\": no doc.go in the working directory")
	}
	dir := os.Getenv(upstreamEnvVar)
	if dir == "" {
		return fmt.Errorf(
			"%s is unset; point it at a newgrounds-inc/ngchat checkout",
			upstreamEnvVar)
	}
	raw, err := os.ReadFile(filepath.Join(dir, specPath))
	if err != nil {
		return err
	}
	commit, err := upstreamCommit(dir)
	if err != nil {
		return err
	}
	src, err := generate(raw, commit)
	if err != nil {
		return err
	}
	return os.WriteFile(outFile, src, 0o644)
}

// upstreamCommit returns the checkout's short HEAD for the generated
// header. The spec's SHA-256 is what identifies the input; the commit is
// only a pointer for a reader who wants the surrounding history.
func upstreamCommit(dir string) (string, error) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "", fmt.Errorf("git rev-parse in %s: %w", dir, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// document is the spec's top level.
type document struct {
	Schema      string           `json:"$schema"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Defs        map[string]*node `json:"$defs"`
	Limits      map[string]int64 `json:"x-limits"`
}

// node is one schema. Every keyword the spec may use is a field, and
// decoding disallows the rest. Bounds, string enums and defaults leave
// the Go type unchanged since validation is the server's job.
type node struct {
	Title                string           `json:"title"`
	Description          string           `json:"description"`
	Type                 string           `json:"type"`
	Const                *string          `json:"const"`
	Enum                 []string         `json:"enum"`
	Properties           map[string]*node `json:"properties"`
	Required             []string         `json:"required"`
	AdditionalProperties *bool            `json:"additionalProperties"`
	Items                *node            `json:"items"`
	OneOf                []*node          `json:"oneOf"`
	Default              json.RawMessage  `json:"default"`
	Minimum              json.RawMessage  `json:"minimum"`
	MaxItems             json.RawMessage  `json:"maxItems"`
	ExclusiveMinimum     json.RawMessage  `json:"exclusiveMinimum"`
	Maximum              json.RawMessage  `json:"maximum"`
	MinLength            json.RawMessage  `json:"minLength"`
	MaxLength            json.RawMessage  `json:"maxLength"`
}

// parse decodes the spec strictly: an unknown keyword anywhere, or a
// "type" that is not a single string, is an error.
func parse(raw []byte) (*document, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var doc document
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("spec uses something this generator does not handle: %w", err)
	}
	return &doc, nil
}

// frame is one top-level message: a oneOf member of ClientMessage or
// ServerMessage.
type frame struct {
	wireName string
	schema   *node
}

// generator accumulates the rendered types; names guards against two
// schemas mapping to one Go identifier.
type generator struct {
	buf         bytes.Buffer
	names       map[string]bool
	serverNames map[string]bool
	pending     []pendingType
}

// pendingType is a nested object discovered while rendering a parent,
// emitted after it so the file reads top-down.
type pendingType struct {
	name, doc string
	schema    *node
}

// generate renders protocol_gen.go from the spec bytes, gofmt'd.
func generate(raw []byte, commit string) ([]byte, error) {
	doc, err := parse(raw)
	if err != nil {
		return nil, err
	}
	client, err := frames(doc, "ClientMessage", "Client")
	if err != nil {
		return nil, err
	}
	server, err := frames(doc, "ServerMessage", "Server")
	if err != nil {
		return nil, err
	}

	g := &generator{names: map[string]bool{}, serverNames: map[string]bool{}}
	for _, f := range server {
		g.serverNames[f.wireName] = true
	}

	sum := sha256.Sum256(raw)
	fmt.Fprintf(&g.buf, "// Code generated by internal/protocol/gen from newgrounds-inc/ngchat %s; DO NOT EDIT.\n", commit)
	fmt.Fprintf(&g.buf, "// Source: %s\n// SHA-256: %s\n\n", specPath, hex.EncodeToString(sum[:]))
	g.buf.WriteString("package protocol\n\nimport \"encoding/json\"\n\n")

	if err := g.limits(doc.Limits); err != nil {
		return nil, err
	}
	if err := g.frameNames(append(append([]frame{}, client...), server...)); err != nil {
		return nil, err
	}
	for _, set := range []struct {
		dir    string
		frames []frame
	}{{"client→server", client}, {"server→client", server}} {
		for _, f := range set.frames {
			if err := g.frame(f, set.dir); err != nil {
				return nil, err
			}
		}
	}
	g.decoder(server)

	src, err := format.Source(g.buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("generated source does not parse: %w", err)
	}
	return src, nil
}

// frames lists a direction's frames, checking each carries the title
// and name discriminator the rest of the generator relies on.
func frames(doc *document, def, prefix string) ([]frame, error) {
	union, ok := doc.Defs[def]
	if !ok || len(union.OneOf) == 0 {
		return nil, fmt.Errorf("spec has no $defs.%s.oneOf", def)
	}
	seen := map[string]bool{}
	var out []frame
	for i, s := range union.OneOf {
		name, err := discriminator(s)
		if err != nil {
			return nil, fmt.Errorf("%s.oneOf[%d]: %w", def, i, err)
		}
		if !strings.HasPrefix(s.Title, prefix) || !strings.HasSuffix(s.Title, "Frame") {
			return nil, fmt.Errorf("%s.oneOf[%d]: title %q is not %s…Frame", def, i, s.Title, prefix)
		}
		if seen[name] {
			return nil, fmt.Errorf("%s: frame name %q appears twice", def, name)
		}
		seen[name] = true
		out = append(out, frame{wireName: name, schema: s})
	}
	return out, nil
}

// discriminator returns an object schema's name const.
func discriminator(s *node) (string, error) {
	if s.Type != "object" {
		return "", fmt.Errorf("frame is %q, not an object", s.Type)
	}
	p, ok := s.Properties["name"]
	if !ok || p.Const == nil || p.Type != "string" {
		return "", fmt.Errorf("frame %q has no string name const", s.Title)
	}
	if !isRequired(s, "name") {
		return "", fmt.Errorf("frame %q does not require name", s.Title)
	}
	return *p.Const, nil
}

// limits emits x-limits as untyped constants.
func (g *generator) limits(limits map[string]int64) error {
	if len(limits) == 0 {
		return nil
	}
	g.buf.WriteString("// Size limits from the spec's x-limits: the server's contract for how\n")
	g.buf.WriteString("// large frames and their lists may grow.\nconst (\n")
	for _, k := range sortedKeys(limits) {
		id := goName(k)
		if err := g.claim(id); err != nil {
			return err
		}
		fmt.Fprintf(&g.buf, "\t%s = %d\n", id, limits[k])
	}
	g.buf.WriteString(")\n\n")
	return nil
}

// frameNames emits every frame's name discriminator as <Title>Name, the
// constant constructors and the decoder use instead of a string literal.
func (g *generator) frameNames(all []frame) error {
	g.buf.WriteString("// Frame names: the name discriminator each frame carries on the wire.\nconst (\n")
	for _, f := range all {
		id := f.schema.Title + "Name"
		if err := g.claim(id); err != nil {
			return err
		}
		fmt.Fprintf(&g.buf, "\t%s = %q\n", id, f.wireName)
	}
	g.buf.WriteString(")\n\n")
	return nil
}

// frame emits a frame's struct and any nested types.
func (g *generator) frame(f frame, dir string) error {
	title := f.schema.Title
	if err := g.claim(title); err != nil {
		return err
	}
	doc := fmt.Sprintf("%s is the %s %q frame.", title, dir, f.wireName)
	if f.schema.Description != "" {
		doc += "\n\n" + f.schema.Description
	}
	if err := g.object(title, doc, f.schema); err != nil {
		return err
	}
	return g.flush()
}

// flush emits nested types queued while rendering a parent, depth first.
func (g *generator) flush() error {
	for len(g.pending) > 0 {
		p := g.pending[0]
		g.pending = g.pending[1:]
		if err := g.claim(p.name); err != nil {
			return err
		}
		if err := g.object(p.name, p.doc, p.schema); err != nil {
			return err
		}
	}
	return nil
}

// object emits one struct. The name field leads, then the rest in the
// spec's (sorted) key order, which keeps marshaled client frames in a
// stable, readable order.
func (g *generator) object(name, doc string, s *node) error {
	g.comment("", doc)
	fmt.Fprintf(&g.buf, "type %s struct {\n", name)
	keys := sortedKeys(s.Properties)
	sort.SliceStable(keys, func(i, j int) bool { return keys[i] == "name" && keys[j] != "name" })
	for _, k := range keys {
		p := s.Properties[k]
		goType, err := g.fieldType(name, k, p, isRequired(s, k))
		if err != nil {
			return fmt.Errorf("%s.%s: %w", name, k, err)
		}
		tag := k
		if !isRequired(s, k) {
			tag += ",omitempty"
		}
		if note := fieldDoc(p); note != "" {
			g.comment("\t", note)
		}
		fmt.Fprintf(&g.buf, "\t%s %s `json:%q`\n", goName(k), goType, tag)
	}
	g.buf.WriteString("}\n\n")
	return nil
}

// fieldType maps a property to a Go type. Integers are int64 throughout
// (the spec bounds them to ±2^53−1 and cannot tell an ID from a
// timestamp). An optional number, boolean or object is a pointer, because
// its zero value is a real value that absence must not be confused with;
// an optional string or array is not, since the protocol never gives ""
// or [] a meaning distinct from absent.
func (g *generator) fieldType(parent, key string, p *node, required bool) (string, error) {
	var t string
	switch p.Type {
	case "string":
		return "string", nil
	case "integer":
		t = "int64"
	case "number":
		t = "float64"
	case "boolean":
		t = "bool"
	case "array":
		if p.Items == nil {
			return "", fmt.Errorf("array without items")
		}
		elem, err := g.elemType(parent, key, p.Items)
		if err != nil {
			return "", err
		}
		return "[]" + elem, nil
	case "object":
		name := g.nestedName(parent, key, "", p)
		g.queue(name, fmt.Sprintf("%s is the %s.%s object.", name, parent, key), p)
		t = name
	default:
		return "", fmt.Errorf("unsupported type %q", p.Type)
	}
	if !required {
		return "*" + t, nil
	}
	return t, nil
}

// elemType maps an array's items. A oneOf of frames stays raw: each row
// is decoded through Decode, which keeps the drift policy (an unknown row
// becomes Unknown) and needs no second, parallel set of row types.
func (g *generator) elemType(parent, key string, items *node) (string, error) {
	if len(items.OneOf) > 0 {
		for i, v := range items.OneOf {
			name, err := discriminator(v)
			if err != nil {
				return "", fmt.Errorf("items.oneOf[%d]: %w", i, err)
			}
			if !g.serverNames[name] {
				return "", fmt.Errorf("items.oneOf[%d]: %q is not a server frame, so Decode cannot read it", i, name)
			}
		}
		return "json.RawMessage", nil
	}
	switch items.Type {
	case "string":
		return "string", nil
	case "integer":
		return "int64", nil
	case "number":
		return "float64", nil
	case "boolean":
		return "bool", nil
	case "object":
		name := g.nestedName(parent, key, "Item", items)
		g.queue(name, fmt.Sprintf("%s is one element of %s.%s.", name, parent, key), items)
		return name, nil
	}
	return "", fmt.Errorf("unsupported array item type %q", items.Type)
}

// nestedName names a nested object: its own title when the spec gives
// one, else the parent's name, the field's, and suffix.
func (g *generator) nestedName(parent, key, suffix string, s *node) string {
	if s.Title != "" {
		return s.Title
	}
	return parent + goName(key) + suffix
}

// queue records a nested type for flush. Its description, when present,
// follows the generated first sentence.
func (g *generator) queue(name, doc string, s *node) {
	if s.Description != "" {
		doc += "\n\n" + s.Description
	}
	g.pending = append(g.pending, pendingType{name: name, doc: doc, schema: s})
}

// fieldDoc is a field's comment: its description, plus, for an array of
// frames, which frames it holds and how to read them.
func fieldDoc(p *node) string {
	doc := p.Description
	if p.Type != "array" || p.Items == nil || len(p.Items.OneOf) == 0 {
		return doc
	}
	var names []string
	for _, v := range p.Items.OneOf {
		names = append(names, *v.Properties["name"].Const)
	}
	note := fmt.Sprintf("Each element is one raw frame (%s); decode it with Decode.",
		strings.Join(names, ", "))
	if doc == "" {
		return note
	}
	return doc + "\n\n" + note
}

// decoder emits decodeServerFrame, the dispatch half of Decode.
func (g *generator) decoder(server []frame) {
	g.buf.WriteString("// decodeServerFrame decodes a server frame by its name into the\n")
	g.buf.WriteString("// matching generated struct, or Unknown for a name the spec does not\n")
	g.buf.WriteString("// list or a payload that does not fit.\n")
	g.buf.WriteString("func decodeServerFrame(name string, data []byte) any {\n\tswitch name {\n")
	for _, f := range server {
		fmt.Fprintf(&g.buf, "\tcase %sName:\n\t\treturn decodeAs[%s](data, name)\n", f.schema.Title, f.schema.Title)
	}
	g.buf.WriteString("\tdefault:\n\t\treturn Unknown{Name: name}\n\t}\n}\n")
}

// claim reserves a Go identifier, failing on a duplicate or an invalid
// one rather than emitting code that does not compile.
func (g *generator) claim(id string) error {
	if !token.IsIdentifier(id) || !token.IsExported(id) {
		return fmt.Errorf("%q is not an exported Go identifier", id)
	}
	if g.names[id] {
		return fmt.Errorf("two spec entries map to the Go name %s", id)
	}
	g.names[id] = true
	return nil
}

// comment writes text as a // comment block at indent, wrapped at
// commentWidth, keeping blank lines as paragraph breaks.
func (g *generator) comment(indent, text string) {
	for i, para := range strings.Split(strings.TrimSpace(text), "\n\n") {
		if i > 0 {
			fmt.Fprintf(&g.buf, "%s//\n", indent)
		}
		for _, line := range wrap(strings.Join(strings.Fields(para), " "), commentWidth) {
			fmt.Fprintf(&g.buf, "%s// %s\n", indent, line)
		}
	}
}

// wrap breaks s into lines of at most width runes, never splitting a
// word.
func wrap(s string, width int) []string {
	var lines []string
	var cur strings.Builder
	for _, w := range strings.Fields(s) {
		if cur.Len() > 0 && len([]rune(cur.String()))+1+len([]rune(w)) > width {
			lines = append(lines, cur.String())
			cur.Reset()
		}
		if cur.Len() > 0 {
			cur.WriteByte(' ')
		}
		cur.WriteString(w)
	}
	if cur.Len() > 0 {
		lines = append(lines, cur.String())
	}
	return lines
}

// initialisms are the words Go style writes in capitals.
var initialisms = map[string]string{"id": "ID", "url": "URL", "motd": "MOTD"}

// goName turns a camelCase JSON key into an exported Go name, with Go's
// initialism capitals: userPageURL → UserPageURL, triggerId → TriggerID.
func goName(key string) string {
	var b strings.Builder
	for _, w := range words(key) {
		if up, ok := initialisms[strings.ToLower(w)]; ok {
			b.WriteString(up)
			continue
		}
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		b.WriteString(string(r))
	}
	return b.String()
}

// words splits camelCase, keeping a run of capitals together:
// userPageURL → user, Page, URL.
func words(s string) []string {
	r := []rune(s)
	var out []string
	start := 0
	for i := 1; i < len(r); i++ {
		lowerToUpper := unicode.IsLower(r[i-1]) && unicode.IsUpper(r[i])
		capsToWord := i+1 < len(r) && unicode.IsUpper(r[i-1]) &&
			unicode.IsUpper(r[i]) && unicode.IsLower(r[i+1])
		if lowerToUpper || capsToWord {
			out = append(out, string(r[start:i]))
			start = i
		}
	}
	return append(out, string(r[start:]))
}

func isRequired(s *node, key string) bool {
	for _, r := range s.Required {
		if r == key {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
