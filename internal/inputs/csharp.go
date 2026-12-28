package inputs

import (
	"regexp"
	"slices"
	"strings"
)

// csharp knows the requests of ASP.NET Core, and on the other side ADO.NET, Dapper and
// Entity Framework.
type csharp struct{}

var (
	csHandler  = regexp.MustCompile(`^(Http(Get|Post|Put|Patch|Delete|Head|Options)|Route|AcceptVerbs)$`)
	csRequest  = regexp.MustCompile(`^(HttpRequest|HttpContext|HttpRequestBase|HttpContextBase|IHttpContextAccessor|HttpRequestMessage|HttpRequestData)$`)
	csService  = regexp.MustCompile(`(Service|Context|Repository|Manager|Handler|Options|Settings|Factory|Client|Provider|Configuration)$`)
	csJudges   = regexp.MustCompile(`^(StringLength|MaxLength|Length|RegularExpression|Range|EmailAddress|Phone|Url|CreditCard|AllowedValues|DeniedValues|EnumDataType|Base64String|Compare|FileExtensions)$|Valid|Allowed|OneOf|Unique|Encrypted`)
	csKinds    = map[string]string{"bool": KindBool, "Boolean": KindBool, "Guid": KindID, "char": "character", "DateTime": KindDate, "DateTimeOffset": KindDate, "DateOnly": KindDate, "TimeOnly": KindDate, "TimeSpan": KindDate, "Instant": KindDate}
	csText     = map[string]bool{"string": true, "String": true, "object": true, "dynamic": true, "JsonElement": true, "JsonDocument": true, "JsonNode": true, "JObject": true, "JToken": true, "StringValues": true, "bytes": true, "FormattableString": true}
	csRules    = rules{kinds: csKinds, text: csText, judge: judgeCS, open: true}
	csFree     = rules{kinds: csKinds, text: csText, judge: func(*Node) (bool, bool) { return false, false }, open: true}
	csNumbers  = strings.Fields("int long short byte uint ulong ushort sbyte decimal double float nint Int16 Int32 Int64 UInt32 UInt64 Decimal Double Single Byte BigInteger")
	csConverts = regexp.MustCompile(`^To(U?Int(16|32|64)|Decimal|Double|Single|S?Byte)$`)
)

func init() {
	for _, n := range csNumbers {
		csKinds[n] = KindNumber
	}
}

// judgeCS knows the annotations of data, and by their names rules of the project.
func judgeCS(m *Node) (weak, ok bool) {
	switch m.Name {
	case "Required", "MinLength", "BindRequired", "NotNull":
		return true, true
	case "ValidateNever", "ValidateAntiForgeryToken":
		return false, false
	}
	return false, csJudges.MatchString(m.Name)
}

func (csharp) bare() bool { return true }

func (d csharp) params(r *run, fn *Func) []*value {
	out := make([]*value, len(fn.Params))
	controller := slices.ContainsFunc(fn.Marks, func(m *Node) bool { return csHandler.MatchString(m.Name) })
	rules := csFree
	if controller {
		rules = csRules
	}
	for i, p := range fn.Params {
		if out[i] = d.of(p.Type); p.Target.Op != Var || p.Rest || out[i].request {
			continue
		}
		name, part, whole, other := p.Target.Name, "", false, false
		var says []*Node
		for _, m := range p.Marks {
			said := either(argument(&Node{X: slices.DeleteFunc(slices.Clone(m.X), func(x *Node) bool { return x == nil || x.Op != Entry })}, "Name"), name)
			switch m.Name {
			case "FromQuery":
				part, name = "query", said
			case "FromRoute":
				part, name = "path", said
			case "FromHeader":
				part, name = "headers", said
			case "FromForm":
				part, name = "body", said
			case "FromBody":
				part, whole = "body", true
			case "AsParameters", "FromUri":
				part, whole = "query", true
			case "FromServices", "FromKeyedServices":
				other = true
			default:
				if _, ok := judgeCS(m); ok {
					says = append(says, m)
				}
			}
		}
		simple := csRules.simple(r, p.Type) && p.Type != ""
		_, there := r.inRoute(p.Target.Name)
		switch {
		case other:
			continue
		case part != "":
		case there && simple:
			part = "path"
		case simple:
			part = "query"
		case csService.MatchString(p.Type) || strings.Contains(p.Type, "<"):
			continue
		case strings.HasPrefix(r.route, "GET "):
			part, whole = "query", true
		default:
			part, whole = "body", true
		}
		if whole || !simple {
			name = ""
		}
		at := Pos{fn.Path, p.Target.Line, p.Target.Off}
		v := r.sent(rules, part, name, p.Type, at, 0)
		if v == nil {
			continue
		}
		if part == "path" {
			inPath(v)
		}
		if name != "" {
			for _, m := range says {
				if weak, ok := judgeCS(m); ok {
					r.note(v, Pos{fn.Path, m.Line, m.Off}, m.Text, weak)
				}
			}
		}
		d.ruled(r, v)
		out[i] = v
	}
	return out
}

// of is a value of a type that says what it is for.
func (csharp) of(typ string) *value {
	name, arg, _ := strings.Cut(strings.TrimSuffix(typ, ">"), "<")
	switch {
	case csRequest.MatchString(name):
		return &value{request: true}
	case arg != "" && (name == "DbSet" || name == "IDbSet" || name == "IQueryable" || name == "IOrderedQueryable" || name == "ITable" || name == "Table"):
		return &value{table: arg, static: true}
	}
	return &value{class: typ}
}

// ruled notes the rules of FluentValidation for an object. Whoever writes them has them
// checked, if not here, then before the handler is called.
func (csharp) ruled(r *run, v *value) {
	if v.class == "" || v.static {
		return
	}
	class := r.code.Derived("AbstractValidator", v.class)
	if class == "" {
		return
	}
	made := r.code.Method(class, class)
	if made == nil {
		return
	}
	var look func(n *Node)
	look = func(n *Node) {
		if n == nil {
			return
		}
		if n.Op == Call {
			root := n
			for root.Op == Call && len(root.X) > 0 && root.X[0] != nil && root.X[0].Op == Call {
				root = root.X[0]
			}
			if (root.Name == "RuleFor" || root.Name == "RuleForEach") && len(root.X) > 1 && root.X[1] != nil && root.X[1].Fn != nil {
				x := v
				for _, f := range path(root.X[1].Fn.Body) {
					if x != nil {
						x = x.field(f)
					}
				}
				if x == nil {
					return
				}
				var chain []*Node
				for c := n; c != root; c = c.X[0] {
					chain = append(chain, c)
				}
				for _, c := range slices.Backward(chain) {
					switch c.Name {
					case "NotNull", "NotEmpty", "Empty", "Null":
						r.note(x, Pos{made.Path, c.Line, c.Off}, c.Text, true)
					case "WithMessage", "WithName", "WithErrorCode", "WithSeverity", "WithState", "When", "Unless", "WhenAsync", "UnlessAsync", "Cascade", "OverridePropertyName", "DependentRules", "SetValidator", "ChildRules", "MinimumLength":
					default:
						r.note(x.only(""), Pos{made.Path, c.Line, c.Off}, c.Text, false)
					}
				}
				return
			}
		}
		for _, x := range n.X {
			look(x)
		}
	}
	look(made.Body)
}

// path is what x => x.Address.City names.
func path(n *Node) []string {
	if n == nil || n.Op != Field || len(n.X) == 0 {
		return nil
	}
	return append(path(n.X[0]), n.Name)
}

func (csharp) read(_ *run, name string, at Pos) *value {
	switch name {
	case "Query", "QueryString":
		return fresh("query", "", at)
	case "Form", "Body", "BodyReader", "InputStream", "Files", "Content":
		return fresh("body", "", at)
	case "Headers", "Cookies":
		return fresh("headers", "", at)
	case "RouteValues", "Path", "RouteData":
		return inPath(fresh("path", "", at))
	case "Request", "HttpContext":
		return &value{request: true}
	}
	return nil
}

func (csharp) variable(name string, _ Pos) *value {
	if name == "Request" || name == "HttpContext" {
		return &value{request: true}
	}
	return nil
}

var (
	csSender   = regexp.MustCompile(`(?i)^_?(mediator|sender|publisher|bus|dispatcher|commandBus|queryBus)$`)
	csHandlers = []string{"IRequestHandler", "ICommandHandler", "IQueryHandler", "INotificationHandler", "IHandler"}
)

// callee: what a mediator is sent goes to the handler of its type.
func (d csharp) callee(r *run, c *call) *Func {
	first := c.arg(0)
	if !strings.HasPrefix(c.n.Name, "Send") && !strings.HasPrefix(c.n.Name, "Publish") && !strings.HasPrefix(c.n.Name, "Dispatch") || first.class == "" || first.static || !csSender.MatchString(strings.TrimPrefix(either(c.on(), c.recv.class), "I")) {
		return nil
	}
	for _, base := range csHandlers {
		class := r.code.Derived(base, first.class)
		if class == "" {
			continue
		}
		for _, name := range []string{"Handle", "HandleAsync"} {
			if fn := r.code.Method(class, name); fn != nil {
				d.ruled(r, first)
				c.recv = &value{class: class}
				return fn
			}
		}
	}
	return nil
}

func (csharp) context(r *run, class string) bool {
	return class != "" && (r.extends(class, "DbContext", "IdentityDbContext", "ApiAuthorizationDbContext") || strings.HasSuffix(class, "DbContext"))
}

func (d csharp) member(r *run, v *value, name string, at Pos) *value {
	switch {
	case v.column:
		return v
	case v.result:
		return nil
	case v.table != "" && v.static && v.verb == "row":
		return &value{column: true}
	case name == "Value" || name == "Result" || name == "HasValue":
		if _, ok := r.attr(v.class, name); !ok {
			return v
		}
	case v.statement != "" || csCommand.MatchString(v.class):
		if name == "Parameters" {
			return v
		}
		return nil
	case (name == "Length" || name == "Count") && len(v.labels) > 0:
		return (&value{labels: v.labels}).only(KindNumber)
	case v.table != "" && name == "Local":
		return v
	}
	if v.class == "" || len(v.labels) > 0 {
		return nil
	}
	if name == "Database" && (d.context(r, v.class) || r.code.Type(v.class) == nil) {
		return &value{class: "DatabaseFacade"}
	}
	if c := r.constant(v.class, name, at); c != nil {
		return c
	}
	if v.static {
		return nil
	}
	f, ok := r.attr(v.class, name)
	if !ok {
		if name == "CurrentValues" || name == "Entity" {
			return v
		}
		return nil
	}
	if out := d.of(f.Type); out.request || out.table != "" {
		return out
	}
	if !f.Open {
		if fn := r.code.Method(v.class, name); fn != nil && len(fn.Params) == 0 && fn.Body != nil {
			if got := r.invoke(fn, v, nil, nil); got.text != "" || got.table != "" || got.class != "" || len(got.all()) > 0 {
				return got
			}
		}
	}
	one := strings.TrimPrefix(f.Type, "[]")
	switch {
	case csRules.simple(r, f.Type):
		return &value{}
	case v.loaded && one != f.Type:
		return &value{table: one, static: true}
	case v.loaded:
		return &value{class: f.Type, row: f.Type, loaded: true}
	case one != f.Type:
		return &value{}
	}
	return &value{class: f.Type}
}

func (csharp) put(r *run, in *value, name string, v *value, at Pos) bool {
	switch {
	case name == "CommandText":
		what := effects(v.text)
		if what == "" {
			what = either(procedure(v.text), unknownSQL)
		}
		r.emit(v, at, true, what)
		in.statement = what
		return true
	case name == "Value" && in.statement != "":
		r.emit(v, at, false, in.statement)
		return true
	case in.loaded:
		r.change(in, name, v, at)
		return true
	}
	return false
}

var (
	csCommand  = regexp.MustCompile(`^(I?Db|Sql|Npgsql|MySql|Sqlite|SQLite|Oracle|OleDb|Odbc)(Command|DataAdapter|BatchCommand)$`)
	csParam    = regexp.MustCompile(`^(Sql|Npgsql|MySql|Sqlite|SQLite|Oracle|OleDb|Odbc|Data)Parameter$`)
	csConn     = regexp.MustCompile(`Connection$|^I?DbTransaction$`)
	csConnName = regexp.MustCompile(`(?i)^_?(db|\w*conn|\w*connection)$`)
	csDapper   = regexp.MustCompile(`^(Query|QueryFirst|QueryFirstOrDefault|QuerySingle|QuerySingleOrDefault|QueryMultiple|QueryUnbuffered|Execute|ExecuteScalar|ExecuteReader|ExecuteNonQuery|ExecuteQuery|ExecuteSql|Fetch|Select)$`)
	csRaw      = regexp.MustCompile(`^(FromSqlRaw|ExecuteSqlRaw|SqlQueryRaw|ExecuteSqlCommand|SqlQuery|FromSql|ExecuteSql|FromSqlInterpolated|ExecuteSqlInterpolated|CreateSQLQuery|CreateQuery)$`)
	csPutIn    = regexp.MustCompile(`^(Add|AddRange|Update|UpdateRange|Attach|AttachRange|AddOrUpdate|BulkInsert|BulkUpdate|BulkMerge)$`)
	csLoads    = regexp.MustCompile(`^(First|FirstOrDefault|Single|SingleOrDefault|Last|LastOrDefault|Find|ElementAt|ToList|ToArray|ToHashSet|AsEnumerable|AsAsyncEnumerable|ToDictionary|Load)$`)
	csSaves    = regexp.MustCompile(`^(SaveChanges|SaveEntities|Commit|Complete|Save|SaveChange|CommitTransaction)$`)
	csProc     = regexp.MustCompile(`^\[?\w+\]?(\.\[?\w+\]?)?$`)
	csRepo     = regexp.MustCompile(`(?:Repository\w*|Repo|Store|Dao|DAO)<(\w+)[,>]`)
	csGeneric  = regexp.MustCompile(`^T([A-Z]\w*)?$`)
	csReads    = regexp.MustCompile(`^(Get|Find|List|Read|Query|Search|First|Single|Any|Count|Exists|Fetch)\w*$`)
	csWrites   = regexp.MustCompile(`^(Add|Insert|Update|Create|Save|Upsert|Replace|Store)\w*$`)

	csSame    = regexp.MustCompile(`^(Trim\w*|ToLower\w*|ToUpper\w*|Substring|ToString|Split|Normalize|To(Array|List|HashSet|Immutable\w+)|AsEnumerable|Distinct|DistinctBy|Order\w*|ThenBy\w*|Skip\w*|Take\w*|Reverse|Cast|OfType|First|FirstOrDefault|Single|SingleOrDefault|Last|LastOrDefault|ElementAt\w*|GetString|Pad\w+|ConfigureAwait|GetAwaiter|GetResult|AsSpan|AsMemory|ToCharArray|AsQueryable|Remove|GetValueOrDefault|EnumerateArray|ReadToEnd|GetRawText|AsReadOnly|Clone|Values)$`)
	csLooks   = regexp.MustCompile(`^(StartsWith|EndsWith|Contains|Equals|CompareTo|SequenceEqual|IsSubsetOf|IsMatch|Match|Matches|Exists)$`)
	csWeak    = regexp.MustCompile(`^(IsNullOr(Empty|WhiteSpace)|ThrowIfNull\w*|NotNull\w*|IsNull|NullOr(Empty|WhiteSpace)|Null)$`)
	csJudged  = regexp.MustCompile(`^((Try)?Validate\w*|Check[A-Z]\w*|Verify\w*|Assert\w*|Ensure[A-Z]\w*|Is(Valid|Safe|Allowed|Defined|WellFormed)\w*|Sanitize\w*)$`)
	csFormats = regexp.MustCompile(`\{\d+[^{}]*\}`)
	csClones  = regexp.MustCompile(`^(Deserialize\w*|ReadFromJson|GetFromJson|FromJson|ToObject|Get)$`)
)

// procedure says what a text does that is the name of one, "" for others.
func procedure(text string) string {
	if text != "" && csProc.MatchString(text) {
		return "runs " + text
	}
	return ""
}

func (d csharp) call(r *run, c *call) *value {
	if c.recv.table == "" && strings.Contains(c.recv.class, "<") {
		if x := d.of(c.recv.class); x.table != "" {
			c.recv = x
		}
	}
	if c.recv.request {
		return d.ask(c)
	}
	if v, ok := d.database(r, c); ok {
		return v
	}
	if c.recv.column || slices.ContainsFunc(c.args, func(v *value) bool { return v.column }) {
		out := &value{column: true}
		for _, a := range append([]*value{c.recv}, c.args...) {
			for _, l := range a.all() {
				out.add(l)
			}
		}
		return out
	}
	if c.n.Op == Make {
		return d.make(r, c)
	}
	return d.method(r, c)
}

func (csharp) ask(c *call) *value {
	switch strings.TrimSuffix(c.n.Name, "Async") {
	case "ReadFromJson", "ReadForm", "ReadAsString", "ReadAsStream", "ReadFrom":
		return fresh("body", "", c.at)
	case "GetRouteValue":
		return inPath(fresh("path", c.arg(0).text, c.at))
	case "GetEncodedUrl", "GetDisplayUrl", "GetEncodedPathAndQuery":
		return fresh("query", "", c.at)
	}
	return &value{}
}

func (d csharp) make(r *run, c *call) *value {
	name, _, _ := strings.Cut(c.n.Name, "<")
	switch {
	case name == "StringBuilder":
		return &value{grows: true, labels: c.arg(0).labels, text: c.arg(0).text}
	case name == "string" || name == "String" || name == "StreamReader":
		return c.arg(0)
	case csKinds[name] != "":
		return union(c.args...).only(csKinds[name])
	case strings.HasPrefix(name, "[]") || name == "map" || r.code.Type(name) == nil && (strings.HasSuffix(name, "List") || strings.HasSuffix(name, "Dictionary") || strings.HasSuffix(name, "Set") || name == "KeyValuePair" || name == "DynamicParameters" || name == "SqlParameterCollection"):
		out := &value{}
		if len(c.args) == 2 && c.arg(0).whole {
			out.set(c.arg(0).text, c.arg(1))
			return out
		}
		in := c.arg(0)
		for _, l := range in.labels {
			out.add(l)
		}
		for k, f := range in.fields {
			out.set(k, f)
		}
		return out
	case r.code.Type(name) == nil:
		return &value{class: name}
	}
	return r.made(c, name)
}

// out gives a variable that a function fills its value.
func (c *call) out(i int, v *value) {
	if i < len(c.nodes) && c.nodes[i].Op == Var && c.nodes[i].New {
		c.env.vars[c.nodes[i].Name] = v
	}
}

func (d csharp) method(r *run, c *call) *value {
	name, on := strings.TrimSuffix(c.n.Name, "Async"), either(c.recv.class, c.on())
	first := c.arg(0)
	static := c.recv.static || c.n.X[0] == nil
	text := on == "string" || on == "String"
	switch {
	case c.recv.grows && (strings.HasPrefix(name, "Append") || name == "Insert"):
		more := first
		if name == "Insert" {
			more = c.arg(1)
		}
		if name == "AppendFormat" {
			more = formatted(c.args)
		}
		c.recv.append(more)
		return c.recv
	case c.recv.grows && name == "ToString":
		return &value{labels: c.recv.labels, text: c.recv.text}
	case text && name == "Format" && len(c.args) > 0:
		return formatted(c.args)
	case text && name == "Join" && len(c.args) > 1:
		if len(c.args) == 2 {
			return joined(c.arg(1), first.text)
		}
		return joined(listed(c.args[1:]), first.text)
	case text && name == "Concat":
		return joined(listed(c.args), "")
	case name == "Replace":
		if on == "Regex" {
			r.note(first, c.at, c.n.Text, false)
			return first.only("")
		}
		return union(&value{labels: c.recv.labels, text: c.recv.text}, &value{labels: c.arg(1).labels})
	case name == "Escape" && on == "Regex", static && (name == "HtmlEncode" || name == "UrlEncode" || name == "UrlDecode" || name == "EscapeDataString" || name == "Copy" || name == "FromResult"):
		return first
	case (name == "Parse" || name == "ParseExact" || name == "TryParse" || name == "TryParseExact" || name == "ToObject") && (static || on == "Enum"):
		kind := csRules.kind(r, on)
		if on == "Enum" {
			kind = KindChoice
			if first.static {
				first = c.arg(1)
			}
		}
		if kind == "" {
			return &value{}
		}
		got := first.only(kind)
		for i := range c.args {
			c.out(i, got)
		}
		if strings.HasPrefix(name, "Try") {
			return &value{}
		}
		return got
	case on == "Convert" || on == "XmlConvert" || on == "BitConverter":
		switch {
		case csConverts.MatchString(name):
			return first.only(KindNumber)
		case name == "ToDateTime":
			return first.only(KindDate)
		case name == "ToBoolean":
			return first.only(KindBool)
		}
		return first
	case csWeak.MatchString(name):
		for _, a := range append([]*value{c.recv}, c.args...) {
			r.note(a, c.at, c.n.Text, true)
		}
		return first
	case name == "TryGetValue" || name == "TryGetProperty":
		got := element(c.recv)
		if first.whole {
			got = r.field(c.recv, keyName(first.text), c.at)
		} else if len(c.recv.labels) == 0 {
			r.note(first, c.at, c.n.Text, false)
		}
		c.out(1, got)
		return &value{}
	case name == "ContainsKey" || csLooks.MatchString(name):
		weak := slices.ContainsFunc(c.args, func(v *value) bool { return v.whole && v.text == "" })
		for _, a := range append([]*value{c.recv}, c.args...) {
			r.note(a, c.at, c.n.Text, weak)
			if a.fn != nil {
				r.apply(a.fn, element(c.recv))
			}
		}
		if name == "Match" || name == "Matches" {
			return first
		}
		return &value{}
	case name == "GetProperty" || name == "GetValue" || name == "GetValues" || name == "GetValueOrDefault" && len(c.args) > 0 || name == "SelectToken":
		if first.whole {
			return union(r.field(c.recv, keyName(first.text), c.at), &value{labels: c.arg(1).labels})
		}
		if len(first.labels) > 0 && len(c.recv.fields) > 0 {
			r.note(first, c.at, c.n.Text, false)
		}
		return element(c.recv)
	case name == "IndexOf" || name == "GetHashCode" || name == "Count" && first.fn == nil || strings.HasPrefix(name, "GetInt") || name == "GetDecimal" || name == "GetDouble":
		return (&value{labels: c.recv.labels}).only(KindNumber)
	case name == "GetGuid":
		return c.recv.only(KindID)
	case name == "GetBoolean":
		return c.recv.only(KindBool)
	case name == "GetDateTime":
		return c.recv.only(KindDate)
	case csJudged.MatchString(name):
		for _, a := range c.args {
			if strings.HasPrefix(name, "Validate") && a.class != "" && r.code.Derived("AbstractValidator", a.class) != "" {
				d.ruled(r, a)
				continue
			}
			r.note(a.only(""), c.at, c.n.Text, false)
		}
		if strings.HasPrefix(name, "Is") || strings.HasPrefix(name, "Try") || strings.HasPrefix(name, "Validate") {
			return &value{}
		}
		return first
	case name == "SetValues" && c.recv.loaded:
		return d.copies(r, first, c.recv, c.at)
	case (name == "Map" || name == "Adapt" || name == "MapTo" || name == "ProjectTo") && first.fn == nil:
		from := first
		if len(from.all()) == 0 {
			from = c.recv
		}
		to := c.arg(1)
		switch {
		case to.class != "" && !to.static:
			return d.copies(r, from, to, c.at)
		case c.n.Kind != "":
			return r.copied(from, c.n.Kind)
		case c.declared != nil && c.declared.Returns != "":
			return r.copied(from, c.declared.Returns)
		}
		return &value{}
	case csClones.MatchString(name) && c.n.Kind != "":
		from := first
		if len(from.all()) == 0 {
			from = c.recv
		}
		return r.parsed(csFree, from, c.n.Kind, c.at)
	case name == "Add" || name == "AddRange" || name == "TryAdd" || name == "Enqueue" || name == "Push" || name == "Append" || name == "AddDynamicParams" || name == "Prepend":
		switch {
		case len(c.args) > 1 && first.whole:
			c.recv.set(keyName(first.text), c.arg(1))
		case len(c.args) > 1:
			c.recv.put(c.arg(1))
		case name == "AddRange":
			c.recv.put(element(first))
		default:
			c.recv.put(first)
		}
		return c.recv
	case name == "Concat" || name == "Union":
		out := &value{}
		out.put(element(c.recv))
		out.put(element(first))
		return out
	case slices.ContainsFunc(c.args, func(v *value) bool { return v.fn != nil }):
		return d.callbacks(r, c, name)
	case csSame.MatchString(name) && !static:
		return c.recv
	case len(c.args) == 1 && c.declared != nil && len(r.fields(c.declared.Returns)) > 0 && len(first.all()) > 0 && c.declared.Class != "" && strings.Contains(c.declared.Class, "Mapper"):
		return r.copied(first, c.declared.Returns)
	}
	return &value{}
}

// formatted is string.Format("… {0}", x).
func formatted(list []*value) *value {
	out := &value{text: csFormats.ReplaceAllString(list[0].text, "%s")}
	for _, a := range list {
		for _, l := range a.all() {
			out.add(l)
		}
	}
	return out
}

func (d csharp) copies(r *run, from, to *value, at Pos) *value {
	got := r.copied(from, to.class)
	for _, k := range got.keys() {
		if !d.put(r, to, k, got.fields[k], at) {
			to.set(k, got.fields[k])
		}
	}
	if len(got.labels) > 0 {
		if to.loaded {
			r.change(to, "[]", &value{labels: got.labels}, at)
		} else {
			for _, l := range got.labels {
				to.add(l)
			}
		}
	}
	return to
}

// callbacks runs the functions a library is given with the elements of the list.
func (csharp) callbacks(r *run, c *call, name string) *value {
	with := &value{}
	if !c.recv.static && c.n.X[0] != nil {
		with = element(c.recv)
	}
	got := &value{}
	for _, a := range c.args {
		if a.fn != nil {
			got = union(got, r.apply(a.fn, with))
		}
	}
	switch name {
	case "Select", "SelectMany", "ConvertAll", "ToDictionary", "ToLookup", "Zip":
		if name == "SelectMany" {
			got = element(got)
		}
		out := &value{}
		out.put(got)
		return out
	case "Any", "All", "ForEach", "Count", "Sum", "Max", "Min":
		return &value{}
	case "First", "FirstOrDefault", "Single", "SingleOrDefault", "Last", "LastOrDefault", "Find":
		return with
	case "Aggregate", "Run", "StartNew", "Execute", "Invoke":
		return got
	}
	return c.recv
}

// repository is the record a class is for that reads and writes them, or "".
func (csharp) repository(r *run, class string) string {
	if m := csRepo.FindStringSubmatch(class); m != nil {
		return m[1]
	}
	if t := r.code.Type(class); t != nil {
		for _, b := range t.Bases {
			if m := csRepo.FindStringSubmatch(b); m != nil {
				return m[1]
			}
		}
	}
	return ""
}

// record is the name of a table: in a class for any type it is that of what is given.
func (csharp) record(r *run, table string, v *value) string {
	if table != "" && (!csGeneric.MatchString(table) || r.code.Type(table) != nil) {
		return table
	}
	if v != nil && v.class != "" && !csGeneric.MatchString(v.class) && !v.static {
		return v.class
	}
	return "a table"
}

// database handles calls that end in SQL.
func (d csharp) database(r *run, c *call) (*value, bool) {
	name, on := strings.TrimSuffix(c.n.Name, "Async"), c.on()
	first, class := c.arg(0), c.recv.class
	rest := c.args[min(1, len(c.args)):]
	if c.n.Op == Make {
		switch {
		case csCommand.MatchString(name) || name == "CommandDefinition":
			if len(first.all()) == 0 && first.text == "" {
				return &value{class: "DbCommand"}, true
			}
			v := d.asked(r, c, first, true)
			v.class = "DbCommand"
			if name == "CommandDefinition" {
				r.emit(c.given(1, "parameters"), c.at, false, v.statement)
			}
			return v, true
		case csParam.MatchString(name):
			v := &value{}
			if len(c.args) > 1 {
				v.set("Value", c.args[len(c.args)-1])
			}
			return v, true
		}
		return nil, false
	}
	if c.recv.statement != "" || csCommand.MatchString(class) {
		what := either(c.recv.statement, unknownSQL)
		same := &value{statement: what}
		switch {
		case strings.HasPrefix(name, "Add") || name == "SetParameter" || name == "SetString" || name == "Insert":
			for i, a := range c.args {
				if i > 0 || len(c.args) == 1 {
					r.emit(a, c.at, false, what)
				}
			}
			return same, true
		case strings.HasPrefix(name, "Execute") || name == "Fill":
			return &value{}, true
		}
		return same, true
	}
	if name == "CreateCommand" || name == "GetStoredProcCommand" || name == "GetSqlStringCommand" {
		if len(c.args) > 0 {
			return d.asked(r, c, first, true), true
		}
		return &value{class: "DbCommand"}, true
	}
	conn := csConn.MatchString(class) || class == "" && !c.recv.static && csConnName.MatchString(on)
	if conn && name == "CreateParameter" {
		return &value{statement: unknownSQL}, true
	}
	if csRaw.MatchString(name) && len(c.args) > 0 && (first.text != "" || len(first.labels) > 0) {
		by := d.record(r, c.recv.table, nil)
		what := either(effects(first.text), either(map[bool]string{true: "reads " + by}[c.recv.table != ""], unknownSQL))
		given := strings.HasSuffix(name, "Interpolated") || (name == "FromSql" || name == "ExecuteSql" || name == "SqlQuery") && len(c.args) == 1
		if name == "ExecuteSql" && len(c.args) == 2 && len(c.arg(1).all()) == 0 { // with a CancellationToken
			given = true
		}
		r.emit(first, c.at, !given, what)
		for _, a := range rest {
			r.emit(a, c.at, false, what)
		}
		if c.recv.table != "" {
			return c.recv, true
		}
		return &value{statement: map[bool]string{true: what}[strings.HasPrefix(name, "Create")]}, true
	}
	if csDapper.MatchString(name) && len(c.args) > 0 && first.fn == nil && c.recv.table == "" && (effects(first.text) != "" || conn && (first.text != "" || len(first.labels) > 0)) {
		v := d.asked(r, c, first, true)
		for i, a := range rest {
			if n := c.nodes[i+1]; n.Op == Entry && n.Name != "param" && n.Name != "parameters" {
				continue
			}
			if a.fn == nil {
				r.emit(a, c.at, false, v.statement)
			}
		}
		return &value{}, true
	}
	if conn && (name == "Insert" || name == "Update") && first.class != "" { // Dapper.Contrib
		r.store(first, c.at, first.class)
		return &value{}, true
	}
	context := d.context(r, class)
	switch {
	case csSaves.MatchString(name) && len(r.unsaved) > 0 && len(first.all()) == 0:
		r.save(c.at)
		return &value{}, true
	case context && name == "Set":
		return &value{table: either(c.n.Kind, first.class), static: true}, true
	case context && csPutIn.MatchString(name) && len(c.args) > 0:
		return d.stored(r, c, ""), true
	case context && (name == "Entry" || name == "Attach"):
		return &value{class: first.class, row: first.class, loaded: true, fields: first.fields}, true
	case context && name == "Find":
		r.emit(union(rest...), c.at, false, "reads "+either(c.n.Kind, first.class))
		return &value{class: c.n.Kind, row: c.n.Kind, loaded: true}, true
	}
	if c.recv.table != "" {
		return d.queried(r, c, name), true
	}
	if of := d.repository(r, class); of != "" {
		what := d.record(r, of, first)
		switch {
		case csWrites.MatchString(name) && len(c.args) > 0:
			return d.stored(r, c, what), true
		case csReads.MatchString(name):
			d.asks(r, c, "reads ", what)
			return &value{class: what, row: what, loaded: true}, true
		}
	}
	return nil, false
}

// asked is a call that hands a text to a database.
func (csharp) asked(r *run, c *call, text *value, sure bool) *value {
	if proc := procedure(text.text); proc != "" && effects(text.text) == "" {
		r.emit(text, c.at, true, proc)
		return &value{statement: proc}
	}
	v, _ := r.statement(c, text, nil, sure)
	return v
}

// asks gives values to a query: as they are, or in the condition of a function.
func (csharp) asks(r *run, c *call, verb, table string) {
	for _, a := range c.args {
		if a.fn != nil {
			row := &value{table: table, static: true, verb: "row"}
			a = r.apply(a.fn, row, row)
			if !a.column {
				continue
			}
		}
		if !a.static || a.column {
			r.emit(a, c.at, false, verb+table)
		}
	}
}

// queried is a call on a table.
func (d csharp) queried(r *run, c *call, name string) *value {
	table := c.recv.table
	switch {
	case name == "SetProperty": // of ExecuteUpdate
		of := d.record(r, table, nil)
		for _, a := range c.args[min(1, len(c.args)):] {
			if a.fn != nil {
				a = r.apply(a.fn, &value{table: of, static: true, verb: "row"})
			}
			r.store(a, c.at, of)
		}
		return c.recv
	case csPutIn.MatchString(name) && len(c.args) > 0 || name == "Insert":
		return d.stored(r, c, table)
	case name == "Remove" || name == "RemoveRange" || name == "Include" || name == "ThenInclude" || strings.HasPrefix(name, "OrderBy") || strings.HasPrefix(name, "ThenBy") || name == "TagWith":
		return c.recv
	case name == "ExecuteUpdate":
		if f := c.arg(0).fn; f != nil {
			r.apply(f, c.recv)
		}
		return &value{}
	}
	of := d.record(r, table, nil)
	d.asks(r, c, "reads ", of)
	if csLoads.MatchString(name) {
		return &value{class: of, row: of, loaded: true}
	}
	return c.recv
}

// stored is a record, or a list of them, that is written.
func (d csharp) stored(r *run, c *call, table string) *value {
	what := c.arg(0)
	if what.class == "" && len(what.fields) > 0 && (what.field("#0") != nil || what.field("[]") != nil) {
		what = element(what)
	}
	name := d.record(r, table, what)
	if what.static || what.column {
		return &value{}
	}
	if !what.loaded || len(what.all()) > 0 {
		r.store(what, c.at, name)
	}
	return &value{class: name, row: name, loaded: true, fields: what.fields}
}
