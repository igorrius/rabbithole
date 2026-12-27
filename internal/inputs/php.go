package inputs

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// php knows the requests of Laravel and Symfony, and PDO, mysqli, Doctrine and the
// database of Laravel.
type php struct{}

const phpInput = "input"

func (php) params(r *run, fn *Func) []*value {
	out := make([]*value, len(fn.Params))
	for i, p := range fn.Params {
		v := &value{}
		typ := strings.ToLower(p.Type)
		switch {
		case r.extends(p.Type, "Request", "FormRequest", "ServerRequestInterface") || strings.HasSuffix(p.Type, "Request"):
			v = &value{request: true}
			ruledBy(r, p.Type)
		case r.record(p.Type) || p.Target.Op != Var:
		case p.Type == "" || typ == "string" || typ == "int" || typ == "float" || typ == "bool" || typ == "mixed":
			v = fresh("path", p.Target.Name, Pos{fn.Path, p.Target.Line, p.Target.Off})
			v.labels[0].inPath = true
			switch typ {
			case "int", "float":
				v.labels[0].kind = KindNumber
			case "bool":
				v.labels[0].kind = KindBool
			}
		}
		out[i] = v
	}
	return out
}

// ruledBy reads the rules of a form request.
func ruledBy(r *run, class string) {
	if class == "Request" || class == "ServerRequestInterface" {
		return
	}
	rules := r.code.Method(class, "rules")
	if rules == nil {
		r.ruled = true // they are somewhere else, and nothing is known of them
		return
	}
	if !r.rules(rules.Body, rules.Path) {
		r.ruled = true
	}
}

var (
	phpWeakRule = regexp.MustCompile(`^(required\w*|nullable|sometimes|string|present|filled|bail|array)$`)
	phpLastKey  = regexp.MustCompile(`(\.\*)+(\.|$)`)
	ruleWord    = regexp.MustCompile(`[A-Za-z_]+(?::[^|'"]*)?`)
)

// rules notes those written as 'name' => 'required|max:20'; false if there are none, or
// others next to them.
func (r *run) rules(n *Node, path string) bool {
	found, sure := false, true
	var walk func(n *Node)
	walk = func(n *Node) {
		if n == nil {
			return
		}
		if n.Op == Object {
			for _, x := range n.X {
				if x == nil || x.Op != Entry || x.Name == "" || len(x.X) == 0 {
					sure = false
					continue
				}
				found = true
				r.rule(x, path)
			}
			return
		}
		if n.Op == Call {
			sure = false
		}
		if n.Op == Function {
			return
		}
		for _, x := range n.X {
			walk(x)
		}
	}
	walk(n)
	return found && sure
}

func (r *run) rule(x *Node, path string) {
	name := strings.TrimSuffix(phpLastKey.ReplaceAllString(x.Name, "."), ".")
	weak, kind := true, ""
	var walk func(n *Node)
	walk = func(n *Node) {
		if n == nil {
			return
		}
		switch n.Op {
		case Const:
			for _, w := range ruleWord.FindAllString(n.Text, -1) {
				w, _, _ = strings.Cut(w, ":")
				switch {
				case w == "integer" || w == "numeric" || w == "decimal" || w == "digits":
					kind = KindNumber
				case w == "boolean" || w == "accepted":
					kind = KindBool
				case strings.HasPrefix(w, "date"):
					kind = KindDate
				case w == "uuid" || w == "ulid":
					kind = KindID
				}
				weak = weak && phpWeakRule.MatchString(w)
			}
		case Object, List, Concat, Entry, Either:
			for _, y := range n.X {
				walk(y)
			}
		default:
			weak = false // Rule::in(…)
		}
	}
	walk(x.X[0])
	v := fresh(phpInput, name, Pos{})
	r.note(v, Pos{path, x.Line, x.Off}, x.Text, weak)
	if kind != "" {
		r.kinds[phpInput+":"+name] = kind
	}
}

func (php) read(_ *run, name string, at Pos) *value {
	switch name {
	case "query", "request", "cookies", "headers": // the bags of Symfony
		return fresh(phpInput, "", at)
	case "attributes", "files", "server", "session":
		return nil
	}
	return fresh(phpInput, name, at)
}

func (php) variable(name string, at Pos) *value {
	switch name {
	case "_GET", "_POST", "_REQUEST", "_COOKIE":
		return fresh(phpInput, "", at)
	}
	return nil
}

// callee: a scope is declared as scopeActive($query) and called as active().
func (php) callee(r *run, c *call) *Func {
	n, row := c.n.Name, c.recv.row
	if row == "" && r.record(c.recv.class) {
		row = c.recv.class
	}
	if row == "" || n == "" {
		return nil
	}
	first, size := utf8.DecodeRuneInString(n)
	f := r.code.Method(row, "scope"+string(unicode.ToUpper(first))+n[size:])
	if f != nil {
		c.args = append([]*value{c.recv}, c.args...)
		c.nodes = append([]*Node{{Op: Var}}, c.nodes...)
	}
	return f
}

var (
	phpOne     = regexp.MustCompile(`^(input|get|post|query|string|str|json|cookie|header|old|getContent|toArray|all|only|except|collect|safe|validated)$`)
	phpAsks    = regexp.MustCompile(`^(query|exec|prepare|execute|executeQuery|executeStatement|executeUpdate|fetch\w+|select|selectOne|scalar|insert|update|delete|statement|unprepared|affectingStatement|raw|createQuery|createNativeQuery|get_results|get_row|get_var|get_col|real_query|multi_query|cursor)$`)
	phpText    = regexp.MustCompile(`^((or)?(where|having)Raw|(orderBy|select|groupBy|from|join)Raw)$`)
	phpTextFn  = regexp.MustCompile(`^(mysqli_query|mysqli_prepare|mysqli_real_query|mysqli_multi_query|pg_query|pg_query_params|pg_send_query|mysql_query|sqlite_query)$`)
	phpStmt    = regexp.MustCompile(`^(execute|bindValue|bindParam|bind_param|setParameter|setParameters|executeQuery|executeStatement|execute_query)$`)
	phpStores  = regexp.MustCompile(`^(create|createQuietly|forceCreate|insert|insertGetId|insertOrIgnore|upsert|update|updateQuietly|updateOrCreate|updateOrInsert|firstOrCreate|createMany|createOrFirst|increment|decrement)$`)
	phpFills   = regexp.MustCompile(`^(fill|forceFill|make|firstOrNew|setAttribute)$`)
	phpSaves   = regexp.MustCompile(`^(save|saveQuietly|saveOrFail|push)$`)
	phpWhere   = regexp.MustCompile(`^((or)?[wW]here(?:In|NotIn|Not|Like|Date|Between|Column|Has|Relation)?|find|findOrFail|findMany|firstWhere|having|whereKey|when)$`)
	phpRelates = regexp.MustCompile(`^(hasMany|hasOne|belongsTo|belongsToMany|morphMany|morphOne|morphToMany|morphedByMany|hasManyThrough|hasOneThrough)$`)

	phpNumber  = regexp.MustCompile(`^(intval|floatval|doubleval|abs|ceil|floor|round|count|sizeof|strlen|mb_strlen|max|min|strtotime|crc32)$`)
	phpQuotes  = regexp.MustCompile(`^(quote|quoteIdentifier|real_escape_string|escape_string|mysqli_real_escape_string|mysqli_escape_string|pg_escape_\w+|esc_sql|addslashes|escape)$`)
	phpSame    = regexp.MustCompile(`^(trim|ltrim|rtrim|chop|strtolower|strtoupper|mb_strtolower|mb_strtoupper|ucfirst|lcfirst|ucwords|mb_convert_case|mb_convert_encoding|substr|mb_substr|strval|urldecode|rawurldecode|urlencode|rawurlencode|html_entity_decode|htmlspecialchars|htmlentities|strip_tags|nl2br|stripslashes|e|strrev|str_repeat|json_encode|json_decode|serialize|unserialize|base64_decode|base64_encode|array_values|array_keys|array_unique|array_reverse|array_slice|array_flip|current|reset|end|array_pop|array_shift|collect|iterator_to_array|explode|str_split|wordwrap|head|last|value|tap|clone)$`)
	phpSameOn  = regexp.MustCompile(`^(trim|ltrim|rtrim|lower|upper|title|ucfirst|toString|value|values|keys|toArray|all|unique|reverse|sort|limit|squish|slice|jsonSerialize|toJson|first|last|except|only|collect|__toString|append|prepend|finish|start|merge|flatten|filter|ascii|safe|validated|stripTags)$`)
	phpAll     = regexp.MustCompile(`^(sprintf|vsprintf|array_merge|array_replace|array_combine|array_intersect_key|array_diff_key|compact|array_merge_recursive|strtr|str_pad)$`)
	phpLooks   = regexp.MustCompile(`^(in_array|array_key_exists|key_exists|preg_match|preg_match_all|ctype_\w+|filter_var|str_contains|str_starts_with|str_ends_with|strpos|stripos|mb_strpos|array_search|is_numeric|is_int|checkdate|strcmp|strcasecmp|hash_equals|password_verify|method_exists|class_exists|fnmatch|is|contains|startsWith|endsWith|isMatch|isUuid|isUrl|tryFrom|from|hasColumn|is_a|is_subclass_of)$`)
	phpNothing = regexp.MustCompile(`^(isset|empty|is_null|is_string|is_array|blank|filled|has|hasAny|missing|isNotEmpty|isEmpty|exists|is_object)$`)
	phpJudges  = regexp.MustCompile(`^(validate\w*|assert\w*|check[A-Z]?\w*|verify\w*|ensure\w*|is(Valid|Allowed)\w*|allowIf|denyIf)$`)
	phpDates   = regexp.MustCompile(`^(Carbon|CarbonImmutable|DateTime|DateTimeImmutable|Date)$`)
)

func (d php) call(r *run, c *call) *value {
	name, on := c.n.Name, c.on()
	free := len(c.n.X) == 0 || c.n.X[0] == nil
	if free && name == "request" && c.n.Op == Call {
		if len(c.args) == 0 {
			return &value{request: true}
		}
		return d.named(r, c, 0)
	}
	// Nothing is known of what a constructor was given.
	if on == "request" && len(c.recv.all()) == 0 && c.recv.class == "" && c.recv.row == "" && c.n.X[0].Op == Field && phpOne.MatchString(name) {
		return d.ask(r, c)
	}
	if c.recv.request || c.recv.class == "Request" && phpOne.MatchString(name) {
		return d.ask(r, c)
	}
	if c.recv.class == "Validator" && name == "make" || name == "validate" && len(c.args) > 1 && c.arg(0).request {
		if !d.judged(r, c, 1) {
			r.note(&value{labels: []label{{part: phpInput}}}, c.at, c.n.Text, false)
		}
		return c.arg(0)
	}
	if v, ok := d.database(r, c, free); ok {
		return v
	}
	if c.n.Op == Make {
		if phpDates.MatchString(name) {
			return c.arg(0).only(KindDate)
		}
		v := &value{class: name}
		if r.record(name) {
			v.row = name
			d.fill(v, c.arg(0))
		}
		return v
	}
	if phpDates.MatchString(c.recv.class) || phpDates.MatchString(on) {
		return union(c.args...).only(KindDate)
	}
	switch {
	case phpNothing.MatchString(name):
		r.note(c.recv, c.at, c.n.Text, true)
		for _, a := range c.args {
			r.note(a, c.at, c.n.Text, true)
		}
		return &value{}
	case phpLooks.MatchString(name):
		if len(c.recv.labels) > 0 {
			r.note(c.recv, c.at, c.n.Text, false)
		}
		for _, a := range c.args {
			r.note(a, c.at, c.n.Text, false)
		}
		if name == "filter_var" {
			return c.arg(0)
		}
		return &value{}
	case phpQuotes.MatchString(name):
		return union(c.args...).only(KindQuoted)
	case phpJudges.MatchString(name):
		for _, a := range c.args {
			r.note(a.only(""), c.at, c.n.Text, false)
		}
		return &value{}
	}
	if free {
		return d.function(r, c)
	}
	if len(c.recv.all()) > 0 || c.recv.class == "Str" || c.recv.class == "Arr" {
		in := c.recv
		if c.recv.class == "Str" || c.recv.class == "Arr" {
			in = c.arg(0)
			if name == "get" {
				return d.pick(r, in, c.arg(1), c.at)
			}
		}
		switch {
		case name == "replaceMatches":
			r.note(in, c.at, c.n.Text, false)
			return in
		case name == "replace" || name == "implode" || name == "join":
			return union(append([]*value{in}, c.args...)...).only("")
		case name == "map" || name == "each" || name == "transform" || name == "mapWithKeys":
			out := &value{}
			out.put(r.apply(c.arg(0).fn, element(in)))
			return out
		case name == "push" || name == "put" || name == "add":
			c.recv.put(union(c.args...))
			return c.recv
		case phpSameOn.MatchString(name):
			return in
		case name == "get" || name == "getString" || name == "input" || name == "pull":
			return d.pick(r, in, c.arg(0), c.at)
		case name == "getInt" || name == "toInteger" || name == "getDigits":
			return d.pick(r, in, c.arg(0), c.at).only(KindNumber)
		case name == "getBoolean" || name == "toBoolean":
			return d.pick(r, in, c.arg(0), c.at).only(KindBool)
		}
	}
	// A builder stays the same, whatever is said to it.
	out := &value{row: c.recv.row, table: c.recv.table, statement: c.recv.statement, class: c.recv.class}
	for _, a := range c.args {
		if a.fn != nil {
			out = union(out, r.apply(a.fn, &value{row: c.recv.row, table: c.recv.table}))
		}
	}
	return out
}

func (php) pick(r *run, v, name *value, at Pos) *value {
	if name.whole {
		return r.field(v, name.text, at)
	}
	return element(v)
}

func (php) function(r *run, c *call) *value {
	name := c.n.Name
	switch {
	case name == "count" || name == "sizeof":
		return (&value{labels: c.arg(0).labels}).only(KindNumber)
	case phpNumber.MatchString(name):
		return union(c.args...).only(KindNumber)
	case name == "date":
		return c.arg(1).only(KindDate)
	case name == "str_replace" || name == "str_ireplace" || name == "substr_replace":
		return union(c.arg(2), c.arg(1), c.arg(0)).only("")
	case name == "preg_replace" || name == "preg_replace_callback":
		r.note(c.arg(2), c.at, c.n.Text, false)
		return c.arg(2).only("")
	case name == "implode" || name == "join":
		list, between := c.arg(1), c.arg(0)
		if len(c.args) == 1 {
			list, between = c.arg(0), &value{}
		}
		return joined(list, between.text)
	case name == "explode":
		return c.arg(1)
	case name == "array_fill" || name == "array_pad":
		return c.arg(2)
	case name == "data_get" || name == "array_get":
		return php{}.pick(r, c.arg(0), c.arg(1), c.at)
	case name == "array_push" || name == "array_unshift":
		for _, a := range c.args[min(1, len(c.args)):] {
			c.arg(0).put(a)
		}
		return &value{}
	case name == "array_map":
		out := &value{}
		out.put(r.apply(c.arg(0).fn, element(c.arg(1))))
		return out
	case name == "array_filter":
		if f := c.arg(1).fn; f != nil {
			r.apply(f, element(c.arg(0)))
		}
		return c.arg(0)
	case name == "array_walk" || name == "usort" || name == "uasort":
		r.apply(c.arg(1).fn, element(c.arg(0)))
		return &value{}
	case name == "compact":
		out := &value{}
		for _, a := range c.args {
			if v := c.env.get(a.text); a.whole && v != nil {
				out.set(a.text, v)
			}
		}
		return out
	case name == "sprintf" || name == "vsprintf":
		out := union(c.args...).only("")
		out.text = c.arg(0).text
		return out
	case phpAll.MatchString(name):
		return union(c.args...)
	case phpSame.MatchString(name):
		return c.arg(0)
	}
	out := &value{}
	for _, a := range c.args {
		if a.fn != nil {
			out = union(out, r.apply(a.fn))
		}
	}
	return out
}

// named is a field the request is asked for by an argument.
func (php) named(_ *run, c *call, i int) *value {
	k := c.arg(i)
	if !k.whole { // some field
		return fresh(phpInput, "", c.at)
	}
	return fresh(phpInput, strings.ReplaceAll(k.text, ".*", ""), c.at)
}

// ask is a call on the request.
func (d php) ask(r *run, c *call) *value {
	switch name := c.n.Name; name {
	case "validate", "validateWithBag":
		at := 0
		if name == "validateWithBag" {
			at = 1
		}
		if !d.judged(r, c, at) {
			r.note(&value{labels: []label{{part: phpInput}}}, c.at, c.n.Text, false)
		}
		return fresh(phpInput, "", c.at)
	case "only":
		out := &value{}
		names := c.args
		if len(names) == 1 && len(names[0].fields) > 0 {
			names = nil
			for _, k := range c.args[0].keys() {
				names = append(names, c.args[0].fields[k])
			}
		}
		for _, n := range names {
			if n.whole {
				out.set(n.text, fresh(phpInput, n.text, c.at))
			}
		}
		return out
	case "integer", "float", "getInt":
		return d.named(r, c, 0).only(KindNumber)
	case "boolean", "getBoolean":
		return d.named(r, c, 0).only(KindBool)
	case "date":
		return d.named(r, c, 0).only(KindDate)
	case "enum":
		v := d.named(r, c, 0)
		r.note(v, c.at, c.n.Text, false)
		return v
	case "route":
		if len(c.args) == 0 {
			return &value{}
		}
		v := fresh("path", c.arg(0).text, c.at)
		v.labels[0].inPath = true
		return v
	case "has", "filled", "hasAny", "missing", "isNotFilled", "anyFilled", "exists":
		if len(c.args) > 0 {
			r.note(d.named(r, c, 0), c.at, c.n.Text, true)
		}
		return &value{}
	case "merge", "replace":
		return &value{request: true}
	default:
		if !phpOne.MatchString(name) {
			return &value{}
		}
		if len(c.args) == 0 || name == "except" || name == "toArray" || name == "getContent" {
			return fresh(phpInput, "", c.at)
		}
		v := d.named(r, c, 0)
		if def := c.arg(1); len(def.all()) > 0 || def.text != "" {
			v = union(v, &value{labels: def.all()})
		}
		return v
	}
}

// judged notes the rules among the arguments of a call; false if they are not written there.
func (php) judged(r *run, c *call, i int) bool {
	return i < len(c.nodes) && r.rules(c.nodes[i], c.at.Path)
}

// fill puts the fields of an array into a record.
func (php) fill(row, from *value) {
	for _, l := range from.labels {
		row.add(l)
	}
	for k, f := range from.fields {
		row.set(k, f)
	}
}

// database handles calls that end in SQL.
func (d php) database(r *run, c *call, free bool) (*value, bool) {
	name := c.n.Name
	class := c.recv.class
	if c.n.Op == Make {
		if name == "Expression" && len(c.args) > 0 {
			return r.statement(c, c.arg(0), nil, true)
		}
		return nil, false
	}
	if free {
		if phpTextFn.MatchString(name) && len(c.args) > 0 {
			at := min(1, len(c.args)-1)
			return r.statement(c, c.arg(at), c.args[at+1:], true)
		}
		if name == "mysqli_stmt_bind_param" && c.arg(0).statement != "" {
			return d.bound(r, c, c.args[1:], c.arg(0).statement), true
		}
		return nil, false
	}
	if c.recv.statement != "" && phpStmt.MatchString(name) {
		return d.bound(r, c, c.args, c.recv.statement), true
	}
	sure := phpText.MatchString(name) || class == "DB" && phpAsks.MatchString(name)
	if (sure || phpAsks.MatchString(name)) && len(c.args) > 0 {
		if v, ok := r.statement(c, c.arg(0), c.args[1:], sure); ok {
			if c.recv.row != "" || c.recv.table != "" {
				v = &value{row: c.recv.row, table: c.recv.table}
			}
			return v, true
		}
	}
	if name == "table" && c.arg(0).whole {
		return &value{table: strings.Fields(c.arg(0).text + " ?")[0]}, true
	}
	if phpRelates.MatchString(name) && len(c.args) > 0 && c.arg(0).class != "" {
		return &value{row: c.arg(0).class}, true
	}
	what := either(c.recv.row, c.recv.table)
	if what == "" && class != "" && r.record(class) {
		what = class
	}
	if what == "" {
		// $connection->insert('orders', […]) of Doctrine
		if (name == "insert" || name == "update") && len(c.args) > 1 && c.arg(0).whole && c.arg(0).text != "" {
			for _, a := range c.args[1:] {
				r.emit(a, c.at, false, "writes "+c.arg(0).text)
			}
			return &value{}, true
		}
		return nil, false
	}
	same := &value{row: c.recv.row, table: c.recv.table}
	if same.row == "" && same.table == "" {
		same.row = class
	}
	switch {
	case phpStores.MatchString(name):
		for _, a := range c.args {
			r.emit(a, c.at, false, "writes "+what)
		}
		return same, true
	case phpFills.MatchString(name):
		row := c.recv
		if row.row == "" {
			row = same
		}
		if name == "setAttribute" && c.arg(0).whole {
			row.set(c.arg(0).text, c.arg(1))
			return row, true
		}
		for _, a := range c.args {
			d.fill(row, a)
		}
		return row, true
	case phpSaves.MatchString(name) && c.recv.row != "":
		r.emit(c.recv, c.at, false, "writes "+what)
		for _, a := range c.args { // $user->orders()->save($order)
			r.emit(a, c.at, false, "writes "+either(a.row, what))
		}
		return same, true
	case phpWhere.MatchString(name):
		for _, a := range c.args {
			if a.fn != nil {
				r.apply(a.fn, same)
				continue
			}
			r.emit(a, c.at, false, "reads "+what)
		}
		return same, true
	}
	return nil, false
}

func (php) bound(r *run, c *call, args []*value, what string) *value {
	for _, a := range args {
		r.emit(a, c.at, false, what)
	}
	return &value{statement: what}
}
