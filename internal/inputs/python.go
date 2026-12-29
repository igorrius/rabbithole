package inputs

import (
	"regexp"
	"slices"
	"strings"
)

// python knows the requests of FastAPI, Flask and Django, and on the other side the DB-API
// and what looks like it, SQLAlchemy, the models of Django, and Peewee.
type python struct{}

// Names that package syntax gives to what has none in Python.
const (
	PythonRequest = "$request" // the one Flask keeps for all functions
	PythonFormat  = "%"        // "…" % values
)

var (
	pyRequest = regexp.MustCompile(`^(Request|HttpRequest|WSGIRequest|ASGIRequest|HTTPConnection)$`)
	pyReqName = regexp.MustCompile(`^_?(request|req)$`)
	pyVerbs   = regexp.MustCompile(`^(get|post|put|patch|delete|head|options|api_route|websocket)$`)
	pyStrong  = regexp.MustCompile(`^(max_length|pattern|regex|gt|ge|lt|le|multiple_of|max_digits|enum|min_items|max_items)$`)

	pyRules = rules{
		kinds: map[string]string{"int": KindNumber, "float": KindNumber, "Decimal": KindNumber, "PositiveInt": KindNumber, "NonNegativeInt": KindNumber, "conint": KindNumber,
			"bool": KindBool, "StrictBool": KindBool, "StrictInt": KindNumber, "date": KindDate, "datetime": KindDate, "time": KindDate, "timedelta": KindDate, "AwareDatetime": KindDate,
			"UUID": KindID, "UUID4": KindID, "UUID1": KindID, "Literal": KindChoice, "EmailStr": "email address", "HttpUrl": "URL", "AnyUrl": "URL", "AnyHttpUrl": "URL", "IPvAnyAddress": "IP address"},
		text: map[string]bool{"str": true, "Any": true, "bytes": true, "StrictStr": true, "object": true, "SecretStr": true},
		judge: func(m *Node) (weak, ok bool) {
			switch m.Name {
			case "Field", "Query", "Body", "Path", "Form", "Header", "Cookie", "constr", "conint", "conlist", "StringConstraints":
				weak = true
				for _, x := range m.X {
					if x != nil && x.Op == Entry {
						ok = ok || pyStrong.MatchString(x.Name) || x.Name == "min_length"
						weak = weak && !pyStrong.MatchString(x.Name)
					}
				}
				return weak, ok
			case "field_validator", "validator", "AfterValidator", "BeforeValidator", "PlainValidator", "WrapValidator":
				return false, true
			}
			return false, false
		},
	}
)

func (python) bare() bool { return false }

func (python) params(r *run, fn *Func) []*value {
	out := make([]*value, len(fn.Params))
	fast := slices.ContainsFunc(fn.Marks, func(m *Node) bool { return pyVerbs.MatchString(m.Name) })
	first := -1
	given := python{}.injected(fn)
	for i, p := range fn.Params {
		if out[i] = (&value{}); p.Target.Op != Var || p.Keys || p.Rest {
			continue
		}
		at := Pos{fn.Path, p.Target.Line, p.Target.Off}
		if pyRequest.MatchString(p.Type) || p.Type == "" && pyReqName.MatchString(p.Target.Name) {
			out[i] = &value{request: true}
			first = i
			continue
		}
		note, there := r.inRoute(p.Target.Name)
		if !there && fast {
			out[i] = python{}.asked(r, p, at)
			continue
		}
		if !there && len(given) > 0 {
			m := given[0]
			name := p.Target.Name
			if m.Name != "use_kwargs" {
				name, given = "", given[1:]
			}
			out[i] = fresh(partOf(argument(m, "location")), name, at)
			r.note(out[i], Pos{fn.Path, m.Line, m.Off}, "@"+strings.TrimPrefix(m.Text, "@"), false)
			continue
		}
		if fn.Class != "" && i == 0 && pyGiven.MatchString(fn.Name) {
			v := &value{result: true, class: python{}.checker(r, fn.Class, at), labels: fresh("body", "", at).labels}
			r.note(v, at, fn.Name+"("+p.Target.Name+")", false)
			out[i] = v
			continue
		}
		if there || first >= 0 && (p.Type == "" || pyRules.simple(r, p.Type)) {
			v := inPath(fresh("path", p.Target.Name, at))
			v.labels[0].kind = either(pyRules.kind(r, p.Type), map[string]string{"int": KindNumber, "float": KindNumber, "uuid": KindID}[note])
			python{}.marks(r, "path", fn.Path, p)
			out[i] = v
		}
	}
	if fn.Class != "" {
		r.this.set("request", &value{request: true})
		r.this.set("kwargs", inPath(fresh("path", "", Pos{fn.Path, 0, fn.Start})))
		if init := r.code.Method(fn.Class, "__init__"); init != nil {
			r.invoke(init, r.this, nil, nil) // often makes the parser of what is sent
		}
	}
	return out
}

// injected are the decorators that hand what has been sent to the function, in the order
// of its parameters: those of webargs and flask-smorest.
func (python) injected(fn *Func) []*Node {
	var out []*Node
	for _, m := range fn.Marks {
		if m.Name == "arguments" || m.Name == "use_args" || m.Name == "use_kwargs" {
			out = append(out, m)
		}
	}
	return out
}

// partOf is the part of a request that a location of a library names.
func partOf(location string) string {
	switch location {
	case "args", "query", "querystring", "values":
		return "query"
	case "headers", "cookies":
		return "headers"
	case "view_args", "path":
		return "path"
	}
	return "body"
}

// setting is an attribute of a view, or of a class it is made from.
func (d python) setting(r *run, class, name string, at Pos) *value {
	for range 6 {
		if v := r.constant(class, name, at); v != nil {
			return v
		}
		up, ok := r.code.Parent(class)
		if !ok || up == class {
			break
		}
		class = up
	}
	return &value{}
}

// checker is the form or the serializer of a view.
func (d python) checker(r *run, view string, at Pos) string {
	return either(d.setting(r, view, "form_class", at).class, d.setting(r, view, "serializer_class", at).class)
}

// keeps is the model of a form or a serializer.
func (d python) keeps(r *run, class string, at Pos) string {
	if class == "" {
		return ""
	}
	return d.setting(r, class, "Meta.model", at).class
}

// works is the model of a view.
func (d python) works(r *run, view string, at Pos) string {
	q := d.setting(r, view, "queryset", at)
	return either(either(q.table, q.row), either(d.setting(r, view, "model", at).class, d.keeps(r, d.checker(r, view, at), at)))
}

// asked is a parameter that FastAPI fills from the request.
func (python) asked(r *run, p Param, at Pos) *value {
	part := "query"
	for _, m := range p.Marks {
		switch m.Name {
		case "Depends", "Security", "File", "Inject", "Provide":
			return &value{}
		case "Header", "Cookie":
			part = "headers"
		case "Form", "Body":
			part = "body"
		}
	}
	if p.Type == "UploadFile" || p.Type == "[]UploadFile" {
		return &value{}
	}
	if !pyRules.simple(r, p.Type) {
		part = "body"
	}
	v := r.sent(pyRules, part, fieldName(p), p.Type, at, 0)
	if v == nil {
		return &value{}
	}
	if v.class != "" { // of a body the client does not see the name
		v = r.sent(pyRules, part, "", p.Type, at, 0)
	}
	python{}.marks(r, part, at.Path, p)
	return v
}

func fieldName(p Param) string {
	if strings.HasPrefix(p.Type, "[]") || p.Type == "map" {
		return ""
	}
	return p.Target.Name
}

func (python) marks(r *run, part, path string, p Param) {
	for _, m := range p.Marks {
		if weak, ok := pyRules.judge(m); ok {
			r.note(&value{labels: []label{{part: part, name: p.Target.Name}}}, Pos{path, m.Line, m.Off}, m.Text, weak)
		}
	}
}

func (python) read(_ *run, name string, at Pos) *value {
	switch name {
	case "args", "GET", "query_params", "query", "query_string", "rel_url":
		return fresh("query", "", at)
	case "form", "json", "data", "values", "POST", "body":
		return fresh("body", "", at)
	case "cookies", "COOKIES", "headers", "META":
		return fresh("headers", "", at)
	case "view_args", "path_params", "match_info":
		return inPath(fresh("path", "", at))
	}
	return nil
}

func (python) variable(name string, _ Pos) *value {
	if name == PythonRequest {
		return &value{request: true}
	}
	return nil
}

func (python) callee(*run, *call) *Func { return nil }

func (python) record(r *run, class string) bool {
	return r.extends(class, "Model", "SQLModel") && class != "Model"
}

// member: Order.objects is the table, Order.name a column of it.
func (d python) member(r *run, v *value, name string, at Pos) *value {
	switch {
	case v.result:
		return &value{result: true, labels: r.field(&value{labels: v.labels}, name, at).labels}
	case v.table != "" && v.static:
		return &value{column: true}
	case v.table != "" && (name == "c" || name == "columns"):
		return &value{table: v.table, static: true}
	case v.table != "":
		return &value{table: v.table, verb: v.verb}
	case v.loaded: // what belongs to it: order.lines
		if g := r.code.Global(at.Path, v.row+"::"+name); g != nil && !pyLinks.MatchString(g.Name) {
			return nil // a column, not other records
		}
		return &value{table: name}
	case v.class == "" && len(v.all()) == 0 && !v.request && IsClass(name) && r.code.Type(name) != nil: // models.Order
		return &value{class: name, static: true}
	case v.class == "" || len(v.labels) > 0:
		return nil
	case v.static:
		switch name {
		case "objects", "_default_manager", "_base_manager", "query", "all_objects":
			return &value{table: v.class}
		case "__table__":
			return &value{table: v.class}
		}
		t := r.code.Type(v.class)
		if t != nil && t.Enum {
			return &value{}
		}
		if c := r.constant(v.class, name, at); c != nil && c.text != "" {
			return c
		}
		if t != nil && strings.ToUpper(name) != name {
			return &value{column: true, class: v.class}
		}
		return nil
	}
	if c := r.constant(v.class, name, at); c != nil && (c.text != "" || len(c.fields) > 0 || c.table != "" || c.class == pyParser) {
		return c
	}
	if fn := r.code.Method(v.class, name); fn != nil && marked(fn.Marks, "property", "cached_property", "hybrid_property") != nil {
		if got := r.invoke(fn, v, nil, nil); got.class != "" || got.table != "" || got.text != "" || len(got.all()) > 0 {
			return got
		}
	}
	return nil
}

func (python) put(r *run, in *value, name string, v *value, at Pos) bool {
	if in.loaded {
		r.change(in, name, v, at)
		return true
	}
	return false
}

var (
	pyAsks    = regexp.MustCompile(`^(execute|executemany|executescript|exec_driver_sql|execute_sql|execute_query|fetch|fetchrow|fetchval|fetch_all|fetch_one|fetch_val|iterate|scalar|scalars|exec|stream|stream_scalars|query|raw|prepare|mogrify|read_sql|read_sql_query|run_query|select|select_one|sql|cursor)$`)
	pySurely  = regexp.MustCompile(`^(execute|executemany|executescript|exec_driver_sql|fetchrow|fetchval)$`)
	pyBase    = regexp.MustCompile(`(?i)^_*(cur|cursor|c|conn|connection|con|db|database|session|db_?session|engine|tx|transaction|uow)$`)
	pyText    = regexp.MustCompile(`^(text|literal_column|RawSQL|SQL)$`)
	pyMakes   = regexp.MustCompile(`^a?(create|insert|update|get_or_create|update_or_create|bulk_create|bulk_update|insert_many|replace|upsert|values|on_conflict_do_update|on_duplicate_key_update)$`)
	pyWhere   = regexp.MustCompile(`^a?(filter|exclude|get|filter_by|where|having|get_or_none|get_or_404|first_or_404|get_by_id|in_bulk|join|outerjoin)$`)
	pyLoads   = regexp.MustCompile(`^a?(get|first|one|one_or_none|scalar|scalar_one|scalar_one_or_none|all|last|latest|earliest|get_or_none|get_or_404|first_or_404|one_or_404|get_by_id|fetchone|fetchall|unique|create|to_list|iterator|with_for_update)$`)
	pyKeeps   = regexp.MustCompile(`^(add|add_all|merge|bulk_save_objects|save_objects|persist|insert)$`)
	pyLinks   = regexp.MustCompile(`(?i)^(.*relationship|relation|backref|.*ForeignKey|.*ForeignKeyField|OneToOne.*|ManyToMany.*|dynamic_loader|association_proxy)$`)
	pyCommits = regexp.MustCompile(`^(commit|flush)$`)

	pySame    = regexp.MustCompile(`^(strip|lstrip|rstrip|lower|upper|title|capitalize|casefold|swapcase|encode|decode|removeprefix|removesuffix|zfill|ljust|rjust|center|split|rsplit|splitlines|partition|rpartition|expandtabs|translate|copy|deepcopy|model_dump|dict|to_dict|model_dump_json|json|items_list|values|read|tolist|to_list|getvalue|group|groups|groupdict|get_secret_value|isoformat|strftime)$`)
	pySameFn  = regexp.MustCompile(`^(str|repr|bytes|list|tuple|set|frozenset|dict|sorted|reversed|iter|next|copy|deepcopy|asdict|loads|dumps|load|escape|unescape|quote|unquote|quote_plus|unquote_plus|smart_str|force_str|force_text|cast|jsonable_encoder|chain|unidecode|normalize|min|max|parse_qs|secure_filename|slugify|bleach|clean|vars)$`)
	pyNumber  = regexp.MustCompile(`^(int|float|round|abs|sum|ord|hash|to_int|safe_int|Decimal)$`)
	pyDates   = regexp.MustCompile(`^(strptime|fromisoformat|fromtimestamp|parse_date|parse_datetime|isoparse|date|datetime)$`)
	pyLooks   = regexp.MustCompile(`^(startswith|endswith|isdigit|isalnum|isalpha|isnumeric|isdecimal|isidentifier|isascii|index|find|count|issubset|issuperset|isdisjoint|fullmatch|match|search|findall|finditer|full_match)$`)
	pyJudges  = regexp.MustCompile(`^_*(validate\w*|is_valid\w*|check_\w+|verify_\w+|assert\w*|ensure_\w+|is_(safe|allowed)\w*|clean_\w+|sanitize\w*|model_validate\w*|parse_obj\w*|parse_raw)$`)
	pyChecked = regexp.MustCompile(`(Schema|Serializer|Form)$`)
	pyQuotes  = regexp.MustCompile(`^(Identifier|Literal|quote_ident|quote_name|quote_identifier|escape_string|quoted_name|literal)$`)
	pyGiven   = regexp.MustCompile(`^(form_valid|form_invalid|perform_create|perform_update)$`)
	pyFormats = regexp.MustCompile(`\{[^{}]*\}`)
)

func (d python) call(r *run, c *call) *value {
	name := c.n.Name
	if c.recv.request {
		return d.ask(r, c)
	}
	if v, ok := d.database(r, c); ok {
		return v
	}
	if c.recv.column {
		out := &value{column: true}
		for _, a := range c.args {
			for _, l := range a.all() {
				out.add(l)
			}
		}
		return out
	}
	if name == PythonFormat {
		out := union(c.recv, c.arg(0).only(""))
		if c.recv.text == "" {
			return c.recv.only(KindNumber)
		}
		out = out.only("")
		out.text = c.recv.text
		return out
	}
	if c.n.Op == Make {
		return d.make(r, c)
	}
	if len(c.n.X) == 0 || c.n.X[0] == nil {
		return d.function(r, c)
	}
	return d.method(r, c)
}

// make is a call of a class.
func (d python) make(r *run, c *call) *value {
	name := c.n.Name
	t := r.code.Type(name)
	switch {
	case t != nil && t.Enum:
		return c.arg(0).only(KindChoice)
	case t == nil && pyRules.kinds[name] != "":
		return union(c.args...).only(pyRules.kinds[name])
	case pyQuotes.MatchString(name):
		return union(c.args...).only(KindQuoted)
	case name == "Q":
		out := &value{column: true}
		for _, a := range c.args {
			for _, l := range a.all() {
				out.add(l)
			}
		}
		return out
	case r.extends(name, "FlaskForm", "Form") && len(c.args) == 0 && t != nil && t.Fields == nil:
		v := fresh("body", "", c.at)
		r.note(v, c.at, c.n.Text, false)
		return &value{result: true, class: name, labels: v.labels}
	case pyChecked.MatchString(name) && len(c.args) > 0:
		in := c.given(0, "data")
		if len(in.all()) == 0 {
			return &value{class: name}
		}
		v := &value{result: true, class: name, labels: in.all()}
		r.note(v, c.at, c.n.Text, false)
		return v
	}
	v := r.made(c, name)
	if t != nil && r.extends(name, "BaseModel") {
		return r.parsed(pyRules, v, name, c.at)
	}
	if d.record(r, name) {
		v.row = name
	}
	return v
}

func (d python) function(r *run, c *call) *value {
	name := c.n.Name
	switch {
	case name == "cls":
		this := c.env.get("this")
		if this == nil || this.class == "" {
			return &value{}
		}
		v := r.made(c, this.class)
		if d.record(r, this.class) {
			v.row = this.class
		}
		return v
	case name == "len":
		return (&value{labels: c.arg(0).labels}).only(KindNumber)
	case pyNumber.MatchString(name):
		return c.arg(0).only(KindNumber)
	case name == "bool":
		r.note(c.arg(0), c.at, c.n.Text, true)
		return c.arg(0).only(KindBool)
	case pyDates.MatchString(name):
		return c.arg(0).only(KindDate)
	case pyQuotes.MatchString(name):
		return c.arg(0).only(KindQuoted)
	case name == "isinstance":
		weak := len(c.nodes) > 1 && slices.Contains([]string{"str", "dict", "list"}, c.nodes[1].Name)
		r.note(c.arg(0), c.at, c.n.Text, weak)
		return &value{}
	case name == "getattr":
		if k := c.arg(1); k.whole {
			return r.field(c.arg(0), k.text, c.at)
		}
		if c.arg(0).static { // a column of that name, or none
			r.note(c.arg(1), c.at, c.n.Text, false)
			return &value{column: true}
		}
		return &value{}
	case name == "setattr":
		if in := c.arg(0); in.loaded {
			r.change(in, either(c.arg(1).text, "[]"), c.arg(2), c.at)
		} else if k := c.arg(1); k.whole {
			in.set(k.text, c.arg(2))
		} else {
			in.put(c.arg(2))
		}
		return &value{}
	case name == "enumerate" || name == "zip":
		pair := &value{}
		if name == "enumerate" {
			pair.set("#0", &value{})
			pair.set("#1", element(c.arg(0)))
		} else {
			for i, a := range c.args {
				pair.set(keyName(string(rune('0'+min(i, 9)))), element(a))
			}
		}
		out := &value{}
		out.put(pair)
		return out
	case name == "map" || name == "filter":
		var got *value
		if f := c.arg(0).fn; f != nil {
			got = r.apply(f, element(c.arg(1)))
		} else if k := pyRules.kinds[c.argName(0)]; k != "" {
			got = c.arg(1).only(k)
		} else {
			got = element(c.arg(1))
		}
		if name == "filter" {
			return c.arg(1)
		}
		out := &value{}
		out.put(got)
		return out
	case pyJudges.MatchString(name):
		return d.judged(r, c)
	case name == "get_object_or_404" || name == "get_list_or_404":
		if m := either(c.arg(0).table, c.arg(0).class); m != "" {
			for _, a := range c.args[1:] {
				r.emit(a, c.at, false, "reads "+m)
			}
			return &value{row: m, loaded: true}
		}
	case name == "namedtuple" || name == "print":
		return &value{}
	case pySameFn.MatchString(name):
		if len(c.args) > 1 && (name == "min" || name == "max" || name == "chain") {
			return union(c.args...)
		}
		if len(c.args) == 0 {
			return &value{whole: name == "str"}
		}
		if name == "dict" && len(c.named) > 0 {
			v := r.made(c, "")
			for k, f := range c.arg(0).fields {
				if c.nodes[0].Op != Entry {
					v.set(k, f)
				}
			}
			return v
		}
		return c.arg(0)
	}
	return d.callbacks(r, c)
}

// argName is the name of what is given, as in map(int, ids).
func (c *call) argName(i int) string {
	if i < len(c.nodes) && c.nodes[i].Op == Var {
		return c.nodes[i].Name
	}
	return ""
}

// callbacks runs the functions a library is given.
func (python) callbacks(r *run, c *call) *value {
	out := &value{table: c.recv.table, verb: c.recv.verb, statement: c.recv.statement}
	for _, a := range c.args {
		if a.fn != nil {
			out = union(out, r.apply(a.fn))
		}
	}
	return out
}

// judged is a function that by its name checks what it is given.
func (python) judged(r *run, c *call) *value {
	out := &value{}
	for _, a := range c.args {
		for _, l := range a.all() {
			out.add(l)
		}
	}
	if c.recv.result { // the form has been named already
		return &value{}
	}
	if len(c.args) == 0 {
		for _, l := range c.recv.all() {
			out.add(l)
		}
	}
	r.note(out, c.at, c.n.Text, false)
	if class := c.recv.class; c.recv.static && r.code.Type(class) != nil {
		return r.parsed(pyRules, c.arg(0), class, c.at)
	}
	if strings.HasPrefix(strings.TrimLeft(c.n.Name, "_"), "is_") {
		return &value{}
	}
	if len(c.args) == 1 {
		return c.args[0]
	}
	return out
}

func (d python) method(r *run, c *call) *value {
	name, on := c.n.Name, c.on()
	if v := d.parser(r, c); v != nil {
		return v
	}
	if v := d.view(r, c); v != nil {
		return v
	}
	switch on {
	case "json", "orjson", "ujson", "copy", "html", "parse", "urllib", "itertools", "dataclasses":
		if pySameFn.MatchString(name) {
			return c.arg(0)
		}
	case "re", "regex":
		in := c.arg(1)
		if name == "sub" || name == "subn" {
			r.note(c.arg(2), c.at, c.n.Text, false)
			return union(c.arg(2), c.arg(1)).only("")
		}
		if name == "escape" || name == "compile" {
			return c.arg(0)
		}
		r.note(in, c.at, c.n.Text, false)
		return in.only("")
	case "uuid", "decimal", "math":
		return union(c.args...).only(map[string]string{"uuid": KindID}[on] + map[bool]string{true: KindNumber}[on != "uuid"])
	}
	switch {
	case pyDates.MatchString(name) || on == "datetime" || on == "date" || on == "dateutil" || on == "parser" && name == "parse":
		return union(c.args...).only(KindDate)
	case name == "join":
		return joined(c.arg(0), c.recv.text)
	case name == "format" || name == "format_map":
		out := &value{text: pyFormats.ReplaceAllString(c.recv.text, "%s")}
		for _, v := range append([]*value{c.recv}, c.args...) {
			for _, l := range v.all() {
				out.add(l)
			}
		}
		return out
	case name == "replace":
		out := union(&value{labels: c.recv.labels}, c.arg(1).only(""))
		if out.text == "" {
			out.text = c.recv.text
		}
		return out
	case name == "getlist" || name == "get" || name == "pop" || name == "setdefault" || name == "get_all":
		k := c.arg(0)
		switch {
		case !k.whole && len(k.labels) > 0 && len(c.recv.labels) == 0:
			if len(c.recv.fields) == 0 {
				return &value{} // a cache, a client
			}
			r.note(k, c.at, c.n.Text, false)
			return union(element(c.recv), &value{labels: c.arg(1).labels})
		case k.whole:
			v := r.field(c.recv, keyName(k.text), c.at)
			if kind := pyRules.kinds[c.namedNode("type")]; kind != "" {
				v = v.only(kind)
			}
			if def := c.arg(1); len(def.all()) > 0 {
				v = union(v, def)
			}
			return v
		}
		return element(c.recv)
	case name == "items":
		pair := &value{}
		if len(c.recv.labels) > 0 {
			pair.set("#0", &value{labels: c.recv.labels})
		} else {
			pair.set("#0", &value{})
		}
		pair.set("#1", element(c.recv))
		out := &value{}
		out.put(pair)
		return out
	case name == "keys":
		return &value{labels: c.recv.labels}
	case name == "append" || name == "add" || name == "appendleft" || name == "insert" || name == "extend":
		if c.recv.loaded || c.recv.table != "" {
			return &value{}
		}
		for i, a := range c.args {
			if name == "insert" && i == 0 {
				continue
			}
			if name == "extend" {
				a = element(a)
			}
			c.recv.put(a)
		}
		return &value{}
	case name == "update" && c.recv.class == "" && !c.recv.static:
		for _, a := range c.args {
			for k, f := range a.fields {
				c.recv.set(k, f)
			}
			for _, l := range a.labels {
				c.recv.add(l)
			}
		}
		return &value{}
	case pyLooks.MatchString(name):
		r.note(c.recv, c.at, c.n.Text, false)
		for _, a := range c.args {
			r.note(a, c.at, c.n.Text, false)
		}
		return union(append([]*value{c.recv}, c.args...)...).only("")
	case pyJudges.MatchString(name):
		return d.judged(r, c)
	case (name == "load" || name == "loads" || name == "deserialize") && pyChecked.MatchString(c.recv.class):
		v := union(&value{}, c.arg(0))
		r.note(v.only(""), c.at, c.n.Text, false)
		return v
	case pySame.MatchString(name):
		return c.recv
	}
	if len(c.recv.labels) == 0 && c.recv.class == "" && len(c.recv.fields) == 0 && pySameFn.MatchString(name) && name != "load" && name != "next" { // module.escape(x)
		return c.arg(0)
	}
	return d.callbacks(r, c)
}

// pyParser is the class of Flask-RESTful that says what is sent. A value of it has the
// arguments as its fields.
const pyParser = "RequestParser"

// parser handles what is called on one.
func (python) parser(r *run, c *call) *value {
	switch c.n.Name {
	case "add_argument":
		k := c.arg(0)
		if c.recv.class != pyParser || !k.whole {
			return nil
		}
		name := strings.TrimLeft(k.text, "-")
		v := fresh(partOf(c.named["location"].constant()), name, c.at)
		kind := pyRules.kinds[c.namedNode("type")]
		if c.named["choices"] != nil {
			kind = KindChoice
		}
		if t := c.namedNode("type"); c.named["choices"] != nil || c.named["type"] != nil && kind == "" && !pyRules.text[t] {
			r.note(v, c.at, c.n.Text, false)
		}
		c.recv.set(either(c.named["dest"].constant(), name), v.only(kind))
		return c.recv
	case "parse_args":
		if c.recv.class != pyParser || len(c.recv.fields) == 0 {
			v := fresh("body", "", c.at)
			r.note(v, c.at, c.n.Text, false)
			return v
		}
		out := &value{}
		for k, f := range c.recv.fields {
			v := &value{}
			for _, l := range f.labels {
				l.steps = []Pos{c.at}
				v.add(l)
			}
			out.set(k, v)
		}
		return out
	}
	return nil
}

// constant is the text of a value of which all is known.
func (v *value) constant() string {
	if v == nil || !v.whole {
		return ""
	}
	return v.text
}

// view handles what a class-based view inherits from Django and its REST framework.
func (d python) view(r *run, c *call) *value {
	if len(c.n.X) == 0 || c.n.X[0] == nil || c.n.X[0].Op != Var || c.n.X[0].Name != "this" || c.recv.class == "" {
		return nil
	}
	class := c.recv.class
	switch c.n.Name {
	case "get_queryset", "get_object":
		m := d.works(r, class, c.at)
		if m == "" {
			return nil
		}
		if c.n.Name == "get_object" {
			return &value{row: m, loaded: true}
		}
		return &value{table: m}
	case "filter_queryset", "paginate_queryset":
		return c.arg(0)
	case "get_serializer":
		in := c.given(0, "data")
		if c.named["data"] == nil || len(in.all()) == 0 {
			return nil
		}
		v := &value{result: true, class: d.checker(r, class, c.at), labels: in.all()}
		r.note(v, c.at, c.n.Text, false)
		return v
	case "get_form":
		v := &value{result: true, class: d.checker(r, class, c.at), labels: fresh("body", "", c.at).labels}
		r.note(v, c.at, c.n.Text, false)
		return v
	}
	return nil
}

// namedNode is the name that is given for a parameter, as in get("n", type=int).
func (c *call) namedNode(name string) string {
	for _, n := range c.nodes {
		if n.Op == Entry && n.Name == name && len(n.X) > 0 && n.X[0] != nil && n.X[0].Op == Var {
			return n.X[0].Name
		}
	}
	return ""
}

// ask is a call on the request.
func (d python) ask(r *run, c *call) *value {
	switch c.n.Name {
	case "get_json", "json", "get_data", "form", "body", "post", "text", "read":
		return fresh("body", "", c.at)
	}
	return &value{}
}

// database handles calls that end in SQL.
func (d python) database(r *run, c *call) (*value, bool) {
	name, on := c.n.Name, c.on()
	free := len(c.n.X) == 0 || c.n.X[0] == nil
	first := c.arg(0)
	if pyText.MatchString(name) && len(c.args) > 0 && (free && (strings.HasPrefix(c.n.Kind, "sqlalchemy") || strings.HasPrefix(c.n.Kind, "sqlmodel") || strings.HasPrefix(c.n.Kind, "django") || strings.HasPrefix(c.n.Kind, "psycopg")) ||
		c.n.Kind == "" && !free && (on == "sa" || on == "sqlalchemy" || on == "db" || on == "sql")) {
		v, _ := r.statement(c, first, c.args[1:], true)
		v.text = first.text
		return v, true
	}
	if free && c.n.Op == Call {
		switch name {
		case "select", "insert", "update", "delete", "exists":
			if m := either(first.table, first.class); m != "" && (first.static || first.column || first.table != "") {
				verb := "writes"
				if name == "select" || name == "exists" {
					verb = "reads"
				}
				return &value{table: m, verb: verb}, true
			}
		}
	}
	if c.n.Op == Make && name == "Table" && first.whole && first.text != "" {
		return &value{table: first.text}, true
	}
	if free {
		return nil, false
	}
	if c.recv.statement != "" {
		switch name {
		case "bindparams", "execute", "executemany", "fetch", "fetchrow", "fetchval":
			for _, a := range c.args {
				r.emit(a, c.at, false, c.recv.statement)
			}
		case "format": // of psycopg.sql
			for _, a := range c.args {
				r.emit(a, c.at, true, c.recv.statement)
			}
		}
		return &value{statement: c.recv.statement, text: c.recv.text}, true
	}
	if name == "cursor" && len(first.all()) == 0 {
		return &value{verb: "cursor"}, true
	}
	if pyCommits.MatchString(name) && len(r.unsaved) > 0 {
		r.save(c.at)
		return &value{}, true
	}
	if pyAsks.MatchString(name) && len(c.args) > 0 && c.recv.table == "" {
		rest := c.args[1:]
		switch {
		case first.table != "": // session.execute(select(Order)…)
			for _, a := range rest {
				r.emit(a, c.at, false, either(first.verb, "reads")+" "+first.table)
			}
			return d.loaded(first, name), true
		case first.static && first.class != "" && name == "query", first.column && first.class != "" && name == "query":
			return &value{table: first.class}, true
		case first.statement != "":
			for _, a := range rest {
				r.emit(a, c.at, false, first.statement)
			}
			return &value{}, true
		}
		if _, ok := r.statement(c, first, rest, pySurely.MatchString(name) && (c.recv.verb == "cursor" || pyBase.MatchString(on))); ok {
			return &value{}, true
		}
	}
	if (name == "get" || name == "get_one") && first.static && first.class != "" && len(c.args) > 1 {
		r.emit(c.args[1], c.at, false, "reads "+first.class)
		return &value{row: first.class, loaded: true}, true
	}
	if name == "bulk_insert_mappings" || name == "bulk_update_mappings" {
		for _, a := range c.args[min(1, len(c.args)):] {
			r.store(a, c.at, either(first.class, "a table"))
		}
		return &value{}, true
	}
	if pyKeeps.MatchString(name) && len(c.args) > 0 && c.recv.table == "" && (pyBase.MatchString(on) || d.record(r, first.class)) {
		one := first
		if name != "add" && name != "merge" && len(first.fields) > 0 && first.class == "" {
			one = element(first)
		}
		if one.class != "" && !one.static {
			r.store(one, c.at, one.class)
			return &value{row: one.class, loaded: true}, true
		}
	}
	if name == "save" || name == "asave" {
		switch {
		case c.recv.result: // a form or a serializer
			model := d.keeps(r, c.recv.class, c.at)
			if this := c.env.get("this"); model == "" && this != nil {
				model = d.works(r, this.class, c.at)
			}
			r.emit(c.recv, c.at, false, "writes "+either(model, "a table"))
			for _, a := range c.args {
				r.emit(a, c.at, false, "writes "+either(model, "a table"))
			}
			return &value{row: model, loaded: model != ""}, true
		case c.recv.loaded:
			r.save(c.at)
			return c.recv, true
		case d.record(r, c.recv.class):
			r.store(c.recv, c.at, c.recv.class)
			return c.recv, true
		}
	}
	table := c.recv.table
	if table == "" && c.recv.static && d.record(r, c.recv.class) { // Order.create(…) of Peewee
		table = c.recv.class
	}
	if table == "" {
		return nil, false
	}
	same := &value{table: table, verb: c.recv.verb}
	switch {
	case pyAsks.MatchString(name) && effects(first.text) != "", name == "raw" && len(c.args) > 0:
		r.statement(c, first, c.args[1:], true)
	case name == "extra":
		for _, k := range []string{"where", "select", "tables", "order_by"} {
			if v := c.named[k]; v != nil && k != "order_by" {
				r.emit(v, c.at, true, "reads "+table)
			}
		}
	case pyMakes.MatchString(name):
		same.verb = "writes"
		for _, a := range c.args {
			r.store(a, c.at, table)
		}
	case pyWhere.MatchString(name):
		for _, a := range c.args {
			r.emit(a, c.at, false, either(c.recv.verb, "reads")+" "+table)
		}
	}
	return d.loaded(same, name), true
}

// loaded is what a query returns: records, or itself.
func (python) loaded(v *value, name string) *value {
	if name == "all" && v.table != "" { // Django asks further, SQLAlchemy has them all now
		return &value{table: v.table, verb: v.verb, row: v.table, loaded: true}
	}
	if pyLoads.MatchString(name) && v.table != "" {
		return &value{row: v.table, loaded: true}
	}
	return v
}
