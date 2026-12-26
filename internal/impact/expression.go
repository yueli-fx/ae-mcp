package impact

import (
	"reflect"
	"strconv"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
)

// Walk only syntax children, never the parser's file or declaration indexes.
// goja's AST includes nodes in interfaces, slices and embedded structs.
func visit(v reflect.Value, depth int, fn func(any)) bool {
	if depth > 256 {
		return false
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return true
		}
		if v.Kind() == reflect.Pointer {
			fn(v.Interface())
		}
		return visit(v.Elem(), depth+1, fn)
	case reflect.Struct:
		if v.Type().PkgPath() != "github.com/dop251/goja/ast" {
			return true
		}
		for i := 0; i < v.NumField(); i++ {
			field := v.Type().Field(i)
			if !field.IsExported() || field.Name == "DeclarationList" || field.Name == "File" {
				continue
			}
			if !visit(v.Field(i), depth+1, fn) {
				return false
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			if !visit(v.Index(i), depth+1, fn) {
				return false
			}
		}
	}
	return true
}

func ident(x ast.Expression) string {
	if id, ok := x.(*ast.Identifier); ok {
		return id.Name.String()
	}
	return ""
}
func method(call *ast.CallExpression) (ast.Expression, string) {
	switch c := call.Callee.(type) {
	case *ast.DotExpression:
		return c.Left, c.Identifier.Name.String()
	case *ast.BracketExpression:
		if key, ok := c.Member.(*ast.StringLiteral); ok {
			return c.Left, key.Value.String()
		}
	case *ast.Identifier:
		return nil, c.Name.String()
	}
	return nil, ""
}

// Retain selectors for read-only evidence. They do not establish a unique
// effect instance and cannot substitute for ae_effects match-name checks.
func controlKey(call *ast.CallExpression) any {
	if len(call.ArgumentList) != 1 {
		return nil
	}
	switch key := call.ArgumentList[0].(type) {
	case *ast.StringLiteral:
		if value := key.Value.String(); len(value) > 0 && len(value) <= 512 {
			return value
		}
	case *ast.NumberLiteral:
		if i, err := strconv.Atoi(key.Literal); err == nil && i > 0 {
			return i
		}
	}
	return nil
}

func (g *graph) expression(owner Node, e Expression) {
	issue := func(reason string) { g.issue(owner, e.Path, reason) }
	if len(e.Text) > 32768 {
		issue("expression exceeds 32 KiB")
		return
	}
	// Static parsing only. Do not resolve a project-supplied sourceMappingURL.
	program, err := parser.ParseFile(nil, "", e.Text, 0, parser.WithDisableSourceMaps)
	if err != nil {
		issue("unsupported expression syntax")
		return
	}
	var calls []*ast.CallExpression
	shadowed := map[string]bool{}
	if !visit(reflect.ValueOf(program.Body), 0, func(v any) {
		switch n := v.(type) {
		case *ast.CallExpression:
			calls = append(calls, n)
		case *ast.Binding:
			shadowed[ident(n.Target)] = true
		case *ast.FunctionLiteral:
			if n.Name != nil {
				shadowed[n.Name.Name.String()] = true
			}
		}
	}) {
		issue("expression nesting limit")
		return
	}
	consumed := map[*ast.CallExpression]bool{}
	resolveComp := func(c *ast.CallExpression) int {
		consumed[c] = true
		if len(c.ArgumentList) != 1 || shadowed["comp"] {
			issue("dynamic or shadowed comp")
			return 0
		}
		name, ok := c.ArgumentList[0].(*ast.StringLiteral)
		if !ok {
			issue("dynamic comp name")
			return 0
		}
		ids := g.names[name.Value.String()]
		if len(ids) == 0 {
			issue("missing composition")
			return 0
		}
		if len(ids) != 1 {
			issue("ambiguous composition name")
			return 0
		}
		return ids[0]
	}
	parameters := map[*ast.CallExpression]*ast.CallExpression{}
	for _, call := range calls {
		if c, ok := call.Callee.(*ast.CallExpression); ok {
			parameters[c] = call
		}
	}
	controls := map[*ast.CallExpression]Link{}
	for _, call := range calls {
		obj, name := method(call)
		if name != "effect" {
			continue
		}
		link := Link{To: owner, Kind: "expression", Property: e.Path, Effect: controlKey(call)}
		if link.Effect == nil {
			issue("dynamic effect selector")
		}
		if p := parameters[call]; p != nil {
			link.Parameter = controlKey(p)
			if link.Parameter == nil {
				issue("dynamic effect parameter")
			}
		}
		if base, ok := obj.(*ast.CallExpression); ok {
			if _, m := method(base); m == "layer" {
				controls[base] = link
				continue
			}
		}
		switch {
		case obj == nil && !shadowed["effect"] || ident(obj) == "thisLayer" && !shadowed["thisLayer"]:
			link.From, link.Selector = owner, "self"
		case ident(obj) == "parent" && !shadowed["parent"] && g.layers[owner].Parent != 0:
			link.From, link.Selector = Node{owner.Comp, g.layers[owner].Parent}, "parent"
		default:
			issue("indirect effect receiver")
			continue
		}
		g.add(link)
	}
	connect := func(call *ast.CallExpression, src Node, selector string) {
		link := controls[call]
		link.From, link.To, link.Kind, link.Property, link.Selector = src, owner, "expression", e.Path, selector
		g.add(link)
	}
	// A literal comp(...).layer(...) is a layer dependency. Recording a second,
	// broader comp edge here would mark every sibling change as relevant.
	for _, call := range calls {
		obj, name := method(call)
		if name != "layer" {
			continue
		}
		id := owner.Comp
		switch base := obj.(type) {
		case nil:
			if shadowed["layer"] {
				issue("shadowed layer lookup")
				continue
			}
		case *ast.Identifier:
			if ident(base) != "thisComp" || shadowed["thisComp"] {
				issue("indirect layer receiver")
				continue
			}
		case *ast.CallExpression:
			if ident(base.Callee) != "comp" {
				issue("indirect layer receiver")
				continue
			}
			id = resolveComp(base)
			if id == 0 {
				continue
			}
		default:
			issue("indirect layer receiver")
			continue
		}
		if len(call.ArgumentList) != 1 {
			issue("relative or dynamic layer lookup")
			continue
		}
		switch key := call.ArgumentList[0].(type) {
		case *ast.StringLiteral:
			ids := g.labels[id][key.Value.String()]
			switch len(ids) {
			case 0:
				issue("missing layer")
			case 1:
				connect(call, Node{id, ids[0]}, "name")
			default:
				issue("ambiguous layer name")
			}
		case *ast.NumberLiteral:
			index, err := strconv.Atoi(key.Literal)
			layers := g.comps[id].Layers
			if err != nil || index < 1 || index > len(layers) {
				issue("invalid layer index")
				continue
			}
			connect(call, Node{id, layers[index-1].ID}, "index")
		default:
			issue("dynamic layer lookup")
		}
	}
	for _, call := range calls {
		obj, name := method(call)
		if name == "comp" && obj == nil && !consumed[call] {
			if id := resolveComp(call); id != 0 {
				connect(call, Node{Comp: id}, "comp")
			}
		}
		if name == "footage" && obj == nil {
			issue("footage expression outside composition graph")
		}
		if name == "eval" || name == "evalFile" {
			issue("dynamic expression code")
		}
	}
}
