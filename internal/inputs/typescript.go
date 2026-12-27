package inputs

import (
	"regexp"
	"strings"
)

// typescript knows Express, Fastify, Koa, Hono and React Router on one side, and pg, mysql2,
// better-sqlite3, Prisma, Drizzle, Kysely, Knex and what looks like them on the other.
type typescript struct{}

var (
	tsRequest = regexp.MustCompile(`(?i)^_?(req|request|ctx|context|c)$`)
	tsError   = regexp.MustCompile(`(?i)^_?(e|err|error)$`)
)

// params: the request is the first one, except in handlers of errors.
func (typescript) params(_ *run, fn *Func) []*value {
	at := 0
	for i, p := range fn.Params {
		if p.Target.Op == Var && tsRequest.MatchString(p.Target.Name) {
			at = i
			break
		}
	}
	if at == 0 && len(fn.Params) > 0 && fn.Params[0].Target.Op == Var && tsError.MatchString(fn.Params[0].Target.Name) {
		return nil
	}
	out := make([]*value, at+1)
	for i := range out {
		out[i] = &value{}
	}
	out[at] = &value{request: true}
	return out
}

func (typescript) read(_ *run, name string, at Pos) *value {
	switch name {
	case "req", "request", "raw":
		return &value{request: true}
	case "body", "query", "headers", "cookies", "url", "originalUrl", "rawBody", "querystring":
		if name == "url" || name == "originalUrl" || name == "querystring" {
			name = "query"
		}
		return fresh(name, "", at)
	case "params":
		v := fresh(name, "", at)
		v.labels[0].inPath = true
		return v
	}
	return nil
}

func (typescript) variable(string, Pos) *value { return nil }

func (typescript) callee(*run, *call) *Func { return nil }

var (
	tsAsks = regexp.MustCompile(`^(query|queryRow|queryArray|queryObject|execute|exec|prepare|run|all|get|each|one|many|any|none|oneOrNone|manyOrNone|result|stream|\$queryRawUnsafe|\$executeRawUnsafe)$`)
	// tsText take a piece of SQL, whatever it is.
	tsText  = regexp.MustCompile(`^(\$queryRawUnsafe|\$executeRawUnsafe|(where|orWhere|andWhere|having|orderBy|groupBy|select|join|from|with)Raw)$`)
	tsRaw   = regexp.MustCompile(`^(raw|unsafe)$`)
	tsBase  = regexp.MustCompile(`(?i)^(sql|prisma|knex|k?db|trx|tx|client|pool|conn|connection|database|sequelize)$`)
	tsRuns  = regexp.MustCompile(`^(run|get|all|each|iterate|execute|query|bind|values|first|raw)$`)
	tsMakes = regexp.MustCompile(`^(create|createMany|createManyAndReturn|update|updateMany|updateManyAndReturn|upsert)$`)
	tsFinds = regexp.MustCompile(`^(findMany|findFirst|findFirstOrThrow|findUnique|findUniqueOrThrow|deleteMany|aggregate|groupBy|count)$`)
	tsWhere = regexp.MustCompile(`^((or|and)?[wW]here(In|Not|NotIn|Like|ILike|Between)?|having|eq)$`)

	tsSame   = regexp.MustCompile(`^(trim|trimStart|trimEnd|toLowerCase|toUpperCase|toLocaleLowerCase|toLocaleUpperCase|toString|slice|substring|substr|normalize|padStart|padEnd|repeat|at|charAt|sort|reverse|flat|values|keys|entries|toJSON|valueOf|split|join|toFixed|toISOString|text|json)$`)
	tsLooks  = regexp.MustCompile(`^(includes|test|match|matchAll|exec|indexOf|startsWith|endsWith|search|localeCompare)$`)
	tsJudges = regexp.MustCompile(`^(is[A-Z]\w*|validate\w*|assert\w*|check([A-Z]\w*)?|verify\w*|ensure[A-Z]\w*|parse|safeParse|parseAsync|safeParseAsync|cast|equal|strictEqual|ok)$`)
	tsEmpty  = regexp.MustCompile(`^(isEmpty|isNil|isNull|isUndefined|isArray|isString|isObject|isPlainObject|ok)$`)
	tsQuotes = regexp.MustCompile(`^(escape|escapeId|escapeLiteral|escapeIdentifier|quoteIdent|quoteLiteral|quoteIdentifier)$`)
	tsNumber = regexp.MustCompile(`^(Number|parseInt|parseFloat|BigInt)$`)
	tsDates  = regexp.MustCompile(`^(Date|dayjs|moment|parseISO)$`)
	tsCopies = regexp.MustCompile(`^(String|decodeURIComponent|encodeURIComponent|decodeURI|encodeURI|structuredClone|URL|URLSearchParams|pick|omit|Set|Array)$`)
	tsEach   = regexp.MustCompile(`^(map|flatMap|forEach|filter|find|findLast|findIndex|some|every|then)$`)
)

func (d typescript) call(r *run, c *call) *value {
	name := c.n.Name
	if c.recv.request {
		return d.ask(r, c)
	}
	if v, ok := d.database(r, c); ok {
		return v
	}
	on := c.on()
	if c.n.Op == Make {
		switch {
		case tsDates.MatchString(name):
			return union(c.args...).only(KindDate)
		case tsCopies.MatchString(name):
			return c.arg(0)
		}
		return d.callbacks(r, c, nil)
	}
	if len(c.n.X) == 0 || c.n.X[0] == nil || on == "Number" || on == "window" || on == "globalThis" || on == "_" {
		switch {
		case tsNumber.MatchString(name):
			return c.arg(0).only(KindNumber)
		case name == "Boolean":
			r.note(c.arg(0), c.at, c.n.Text, true)
			return c.arg(0).only(KindBool)
		case tsDates.MatchString(name):
			return c.arg(0).only(KindDate)
		case tsCopies.MatchString(name):
			return c.arg(0)
		}
	}
	switch on {
	case "Math":
		return union(c.args...).only(KindNumber)
	case "Date":
		return c.arg(0).only(KindDate)
	case "JSON", "qs", "querystring", "Buffer":
		return union(&value{labels: c.arg(0).all()}, c.arg(0))
	case "Object":
		if name == "hasOwn" {
			r.note(c.arg(1), c.at, c.n.Text, false)
			return &value{}
		}
		return union(c.args...)
	case "Array", "Promise":
		if name == "isArray" {
			r.note(c.arg(0), c.at, c.n.Text, true)
			return &value{}
		}
		if len(c.args) > 1 && c.arg(1).fn != nil {
			return r.apply(c.arg(1).fn, element(c.arg(0)))
		}
		return c.arg(0)
	}
	switch {
	case tsQuotes.MatchString(name):
		return union(c.args...).only(KindQuoted)
	case tsLooks.MatchString(name):
		r.note(c.recv, c.at, c.n.Text, false)
		r.note(c.arg(0), c.at, c.n.Text, false)
		if name == "match" || name == "exec" {
			return union(c.recv, c.arg(0)).only("")
		}
		return &value{}
	case name == "has" || name == "hasOwnProperty":
		r.note(c.arg(0), c.at, c.n.Text, false)
		return &value{}
	case tsJudges.MatchString(name) && len(c.args) > 0:
		out := &value{result: strings.HasPrefix(name, "safeParse") || strings.HasPrefix(name, "validate")}
		for _, a := range c.args {
			for _, l := range a.all() {
				out.add(l)
			}
		}
		weak := tsEmpty.MatchString(name)
		r.note(out, c.at, c.n.Text, weak)
		if strings.HasPrefix(name, "is") {
			return &value{}
		}
		return out
	case (name == "get" || name == "getAll") && len(c.recv.labels) > 0:
		if k := c.arg(0); k.whole {
			return r.field(c.recv, k.text, c.at)
		}
		return element(c.recv)
	case name == "replace" || name == "replaceAll":
		if len(c.nodes) > 0 && c.nodes[0].Op == Const && c.nodes[0].Kind == "regex" {
			r.note(c.recv, c.at, c.n.Text, false)
		}
		return union(&value{labels: c.recv.labels}, c.arg(1).only(""))
	case name == "push" || name == "unshift" || name == "append":
		for _, a := range c.args {
			c.recv.put(a)
		}
		return &value{}
	case name == "set" || name == "add":
		if len(c.args) > 0 && len(c.recv.fields) > 0 {
			c.recv.put(c.args[len(c.args)-1])
		}
		return c.recv
	case name == "concat":
		return union(append([]*value{c.recv}, c.args...)...)
	case name == "join" && len(c.recv.fields) > 0:
		return joined(c.recv, c.arg(0).text)
	case tsSame.MatchString(name):
		return c.recv
	case name == "reduce" && c.arg(0).fn != nil:
		return r.apply(c.arg(0).fn, c.arg(1), element(c.recv))
	case tsEach.MatchString(name) && c.arg(0).fn != nil:
		in := element(c.recv)
		if name == "then" {
			in = c.recv
		}
		got := r.apply(c.arg(0).fn, in)
		switch name {
		case "map", "flatMap":
			out := &value{}
			out.put(got)
			return out
		case "filter":
			return c.recv
		case "find", "findLast":
			return in
		case "then":
			return got
		}
		return &value{}
	}
	return d.callbacks(r, c, nil)
}

// joined is the text of all elements.
func joined(v *value, between string) *value {
	out := v.only("")
	var parts []string
	for _, k := range v.keys() {
		if t := v.fields[k]; t.text != "" || t.whole {
			parts = append(parts, t.text)
		} else {
			parts = append(parts, "%s")
		}
	}
	out.text = strings.Join(parts, between)
	if len(out.text) > maxText {
		out.text = out.text[:maxText]
	}
	return out
}

// callbacks runs the functions a library is given, of whose arguments nothing is known.
func (typescript) callbacks(r *run, c *call, with *value) *value {
	out := &value{table: c.recv.table, verb: c.recv.verb, statement: c.recv.statement}
	for _, a := range c.args {
		if a.fn != nil {
			out = union(out, r.apply(a.fn, with))
		}
	}
	return out
}

// ask is a call on the request.
func (typescript) ask(r *run, c *call) *value {
	name, part := c.n.Name, ""
	k := c.arg(0)
	switch name {
	case "json", "formData", "text", "parseBody", "urlencoded":
		return fresh("body", "", c.at)
	case "valid": // of Hono, after a validator
		v := fresh("body", "", c.at)
		r.note(v, c.at, c.n.Text, false)
		return v
	case "param":
		part = "params"
	case "query", "queries":
		part = "query"
	case "header", "get":
		part = "headers"
	case "cookie":
		part = "cookies"
	default:
		return &value{}
	}
	v := fresh(part, k.text, c.at)
	v.labels[0].inPath = part == "params"
	return v
}

// database handles calls that end in SQL.
func (typescript) database(r *run, c *call) (*value, bool) {
	name, on := c.n.Name, c.on()
	first := c.arg(0)
	if c.recv.statement != "" && tsRuns.MatchString(name) {
		for _, a := range c.args {
			r.emit(a, c.at, false, c.recv.statement)
		}
		return &value{statement: c.recv.statement}, true
	}
	if first.statement != "" && len(c.args) == 1 { // db.execute(sql`…`)
		return &value{}, true
	}
	rest := c.args[min(1, len(c.args)):]
	sure := tsText.MatchString(name) || tsRaw.MatchString(name) && tsBase.MatchString(on)
	if (sure || tsAsks.MatchString(name)) && len(c.args) > 0 {
		text := first
		for _, k := range []string{"text", "sql"} { // { text, values }
			if t := first.field(k); t != nil {
				text = t
				if v := first.field("values"); v != nil {
					rest = append([]*value{v}, rest...)
				}
				break
			}
		}
		if v, ok := r.statement(c, text, rest, sure); ok {
			if name != "prepare" && !tsRaw.MatchString(name) {
				v = &value{}
			}
			if c.recv.table != "" {
				v = &value{table: c.recv.table, verb: c.recv.verb}
			}
			return v, true
		}
	}
	// prisma.order.create({ data })
	if len(c.n.X) > 0 && c.n.X[0] != nil && c.n.X[0].Op == Field {
		where := first.field("where")
		if tsMakes.MatchString(name) {
			var data []*value
			for _, k := range []string{"data", "create", "update"} {
				if v := first.field(k); v != nil && (k == "data" || name == "upsert") {
					data = append(data, v)
				}
			}
			if len(data) > 0 {
				for _, v := range append(data, where) {
					r.emit(v, c.at, false, "writes "+on)
				}
				return &value{}, true
			}
		}
		if tsFinds.MatchString(name) && where != nil {
			r.emit(where, c.at, false, "reads "+on)
			return &value{}, true
		}
	}
	return builder(r, c)
}

// builder handles chains such as db.insert(orders).values({…}) and knex("orders").insert({…}).
func builder(r *run, c *call) (*value, bool) {
	name, on := c.n.Name, c.on()
	first := c.arg(0)
	table := ""
	if first.whole && first.text != "" && !strings.ContainsAny(first.text, " /:") {
		table = first.text
	} else if len(c.nodes) > 0 && c.nodes[0].Op == Var && len(first.all()) == 0 {
		table = c.nodes[0].Name
	}
	if c.recv.table == "" {
		if table == "" || len(first.all()) > 0 {
			return nil, false
		}
		switch name {
		case "insert", "insertInto", "update", "updateTable", "replaceInto", "delete", "deleteFrom", "mergeInto":
			if len(c.args) == 1 {
				return &value{table: table, verb: "writes"}, true
			}
		case "from", "table", "selectFrom", "into":
			if first.whole && (on == "" || strings.ToLower(on[:1]) == on[:1]) {
				return &value{table: table}, true
			}
		case "":
		default:
			if first.whole && (len(c.n.X) == 0 || c.n.X[0] == nil) && tsBase.MatchString(name) { // knex("orders")
				return &value{table: table}, true
			}
		}
		return nil, false
	}
	next := &value{table: c.recv.table, verb: c.recv.verb}
	switch {
	case name == "values" || name == "set" || name == "insert" || name == "update" || name == "upsert" || name == "merge" || name == "onConflictDoUpdate":
		if c.recv.verb == "" && name != "insert" && name != "update" && name != "upsert" {
			return next, true
		}
		next.verb = "writes"
		for _, a := range c.args {
			r.emit(a, c.at, false, "writes "+c.recv.table)
		}
	case tsWhere.MatchString(name):
		for _, a := range c.args {
			r.emit(a, c.at, false, either(c.recv.verb, "reads")+" "+c.recv.table)
		}
	}
	return next, true
}

func either(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
