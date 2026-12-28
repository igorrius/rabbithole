package inputs

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// java knows the requests of Spring, JAX-RS and servlets, and on the other side JDBC and
// the templates of Spring for it, JPA and Hibernate, repositories of Spring Data and
// Panache, and the annotations of MyBatis.
type java struct{}

var (
	javaRequest = regexp.MustCompile(`^(\w*ServletRequest|\w*WebRequest|ServerHttpRequest|ServerRequest|HttpServerRequest|RoutingContext|ContainerRequestContext|UriInfo|HttpHeaders)$`)
	javaSpring  = regexp.MustCompile(`^(Get|Post|Put|Patch|Delete|Request)Mapping$`)
	javaJaxrs   = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)$`)
	javaJudges  = regexp.MustCompile(`^(Pattern|Email|Min|Max|DecimalMin|DecimalMax|Digits|Positive|PositiveOrZero|Negative|NegativeOrZero|Past|PastOrPresent|Future|FutureOrPresent|Range|URL|UUID|CreditCardNumber|CodePointLength|LuhnCheck|EAN|ISBN|SafeHtml)$|Valid|Constraint|Allowed|OneOf|Unique|Matches|InEnum|EnumValue`)

	javaKinds = map[string]string{"int": KindNumber, "Integer": KindNumber, "long": KindNumber, "Long": KindNumber, "short": KindNumber, "Short": KindNumber, "byte": KindNumber, "Byte": KindNumber,
		"double": KindNumber, "Double": KindNumber, "float": KindNumber, "Float": KindNumber, "BigDecimal": KindNumber, "BigInteger": KindNumber, "Number": KindNumber,
		"boolean": KindBool, "Boolean": KindBool, "char": "character", "Character": "character", "UUID": KindID, "Date": KindDate, "Instant": KindDate, "LocalDate": KindDate, "LocalDateTime": KindDate, "LocalTime": KindDate,
		"ZonedDateTime": KindDate, "OffsetDateTime": KindDate, "DateTime": KindDate, "Timestamp": KindDate, "Calendar": KindDate, "Year": KindDate, "YearMonth": KindDate, "Duration": KindDate, "Locale": "locale"}
	javaText  = map[string]bool{"String": true, "CharSequence": true, "Object": true, "JsonNode": true, "JsonElement": true, "bytes": true}
	javaRules = rules{kinds: javaKinds, text: javaText, judge: judgeJava}
	// javaFree are for a body of which nobody has asked that it is valid.
	javaFree = rules{kinds: javaKinds, text: javaText, judge: func(*Node) (bool, bool) { return false, false }}
)

// judgeJava knows Bean Validation, and by their names rules of the project.
func judgeJava(m *Node) (weak, ok bool) {
	switch m.Name {
	case "NotNull", "NotBlank", "NotEmpty", "Nonnull", "NonNull":
		return true, true
	case "Valid", "Validated":
		return false, false
	case "Size", "Length":
		return !slices.ContainsFunc(m.X, func(x *Node) bool { return x != nil && x.Op == Entry && x.Name == "max" }), true
	}
	return false, javaJudges.MatchString(m.Name)
}

func (java) bare() bool { return true }

func (d java) params(r *run, fn *Func) []*value {
	out := make([]*value, len(fn.Params))
	has := func(re *regexp.Regexp) bool {
		return slices.ContainsFunc(fn.Marks, func(m *Node) bool { return re.MatchString(m.Name) })
	}
	spring, jaxrs := has(javaSpring), has(javaJaxrs)
	for i, p := range fn.Params {
		if out[i] = (&value{class: p.Type}); p.Target.Op != Var || p.Rest {
			continue
		}
		if javaRequest.MatchString(p.Type) {
			out[i] = &value{request: true}
			continue
		}
		name, part, whole, other := p.Target.Name, "", false, false
		var says []*Node
		for _, m := range p.Marks {
			said := either(argument(m, "value", "name"), name)
			switch m.Name {
			case "RequestParam", "QueryParam", "QueryValue", "RestQuery", "MatrixVariable":
				part, name = "query", said
			case "PathVariable", "PathParam", "RestPath":
				part, name = "path", said
			case "RequestHeader", "CookieValue", "HeaderParam", "CookieParam", "RestHeader", "RestCookie", "Header":
				part, name = "headers", said
			case "FormParam", "RequestPart", "RestForm", "FormDataParam":
				part, name = "body", said
			case "RequestBody", "Body":
				part, whole = "body", true
			case "ModelAttribute", "BeanParam", "ParameterObject", "RequestBean":
				part, whole = "query", true
			case "Valid", "Validated":
				says = append(says, m)
			case "Parameter", "ApiParam", "Schema", "DefaultValue", "Nullable", "DateTimeFormat", "Encoded", "SuppressWarnings", "Deprecated":
			default:
				if _, ok := judgeJava(m); ok {
					says = append(says, m)
				} else {
					other = true
				}
			}
		}
		simple := javaRules.simple(r, p.Type)
		switch {
		case part != "":
		case other:
			continue
		case spring:
			part, whole = "query", !simple
		case jaxrs:
			part, whole = "body", true
		default:
			continue
		}
		rules := javaFree
		if marked(says, "Valid", "Validated") != nil {
			rules = javaRules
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
		for _, m := range says {
			if weak, ok := judgeJava(m); ok && name != "" {
				r.note(v, Pos{fn.Path, m.Line, m.Off}, m.Text, weak)
			}
		}
		out[i] = v
	}
	return out
}

func (java) read(*run, string, Pos) *value { return nil }

func (java) variable(string, Pos) *value { return nil }

func (java) callee(*run, *call) *Func { return nil }

// entity reports whether a class is that of a database record.
func (java) entity(r *run, class string) bool {
	t := r.code.Type(class)
	return t != nil && marked(t.Marks, "Entity", "Table", "MappedSuperclass", "TableName") != nil
}

func (d java) member(r *run, v *value, name string, at Pos) *value {
	if v.result || v.class == "" || len(v.labels) > 0 {
		return nil
	}
	if c := r.constant(v.class, name, at); c != nil {
		return c
	}
	if v.static {
		return nil
	}
	f, ok := r.attr(v.class, name)
	if !ok {
		return nil
	}
	if v.loaded && d.entity(r, f.Type) {
		return &value{class: f.Type, row: f.Type, loaded: true}
	}
	if javaRules.simple(r, f.Type) {
		return &value{}
	}
	return &value{class: f.Type}
}

func (java) put(r *run, in *value, name string, v *value, at Pos) bool {
	if in.loaded {
		r.change(in, name, v, at)
		return true
	}
	return false
}

var (
	javaAsks    = regexp.MustCompile(`^(query\w*|update|batchUpdate|execute\w*|addBatch|fetch\w*|select\w*|resultQuery|createQuery|createUpdate|sql|nativeQuery|rawQuery|run\w*)$`)
	javaJDBC    = regexp.MustCompile(`Jdbc(Template|Operations|Client)$|^QueryRunner$`)
	javaBase    = regexp.MustCompile(`(?i)^(\w*jdbc(template|client|operations)?|stmt|statement|template)$`)
	javaCreates = regexp.MustCompile(`^create(Native|SQL|Named|Selection|Mutation|NativeMutation|StoredProcedure)?Query$`)
	javaManager = regexp.MustCompile(`^(EntityManager|\w*Session|HibernateTemplate|\w*StatelessSession|R2dbcEntityTemplate|JdbcAggregateTemplate|MongoTemplate|TestEntityManager)$`)
	javaMgrName = regexp.MustCompile(`(?i)^_?(em|\w*entityManager|session|currentSession)$`)
	javaStores  = regexp.MustCompile(`^(save\w*|persist\w*|merge|insert\w*|update\w*|upsert|replace|add)$`)
	javaFinds   = regexp.MustCompile(`^(find|getReference|get|load|byId|findById|getById)$`)
	javaRepo    = regexp.MustCompile(`(?:Repository\w*|Dao|DAO|Mapper|Repo|Specification\w*|DaoImpl)<(\w+)[,>]`)
	javaRepoRe  = regexp.MustCompile(`^(find|get|read|query|search|stream|exists|count|list|delete|remove|select)\w*$`)
	javaBinds   = regexp.MustCompile(`^(set[A-Z]\w*|bind\w*|params?|paramSource|addValue|addParameter|define)$`)
	javaLimits  = regexp.MustCompile(`^set(MaxResults|FirstResult|FetchSize|QueryTimeout|LockMode|Hint|MaxRows|Cacheable|ReadOnly|FlushMode|ResultTransformer|EscapeProcessing|TupleTransformer)$`)

	javaSame    = regexp.MustCompile(`^(trim|strip\w*|toLowerCase|toUpperCase|substring|toString|intern|split|toCharArray|getBytes|chars|asText|textValue|get|orElseThrow|orElseNull|stream|parallelStream|collect|toList|toSet|toArray|iterator|next|block|join|getBody|sorted|distinct|limit|skip|getFirst|getLast|findFirst|findAny|values|clone|repeat|normalize|entrySet|getValue|peek|boxed|readAllBytes|lines|build|unwrap|nullsLast|elements|nextElement|subList)$`)
	javaSameFn  = regexp.MustCompile(`^(valueOf|toString|of|ofNullable|asList|copyOf|unmodifiable\w+|requireNonNull\w*|just|trim\w*|strip\w*|lowerCase|upperCase|toLowerCase|toUpperCase|default\w*|capitalize|uncapitalize|substring\w*|remove\w*|htmlEscape\w*|escape\w*|unescape\w*|encode\w*|decode\w*|readTree|firstNonNull|newArrayList|newHashSet|singleton\w*|toArray|checkNotNull|nullToEmpty|emptyToNull|toList|fromIterable)$`)
	javaNumber  = regexp.MustCompile(`^(parse(Int|Long|Double|Float|Short|Byte)|asInt|asLong|asDouble|(int|long|double|float)Value\w*|length|size|toInt|toLong|createInteger|createLong|tryParse|hashCode|indexOf|mapToInt|mapToLong|signum)$`)
	javaLooks   = regexp.MustCompile(`^(matches|startsWith|endsWith|contains\w*|equals|equalsIgnoreCase|compareTo\w*|regionMatches|lookingAt|find)$`)
	javaWeak    = regexp.MustCompile(`^(is(Not)?(Empty|Blank|Null)|nonNull|has(Text|Length)|isPresent|(not|is|check|require)N(otN|onN)?ull\w*|notNull|notEmpty|notBlank|isAnyBlank|isAnyEmpty|isNoneBlank|hasLength)$`)
	javaJudged  = regexp.MustCompile(`^(validate\w*|check[A-Z]\w*|verify\w*|assert\w*|ensure[A-Z]\w*|require[A-Z]\w*|is(Valid|Safe|Allowed|Numeric|Alpha|Alphanumeric|Digits|Creatable|Parsable|Number)\w*|sanitize\w*|whitelist\w*|clean)$`)
	javaFormats = regexp.MustCompile(`%(\d+\$)?[-#+ 0,(]*\d*(\.\d+)?[a-zA-Z]`)
	javaCopies  = regexp.MustCompile(`^(map|convertValue|convert|readValue|treeToValue|fromJson|copyProperties|toBean|copyBean)$`)
	javaBatis   = regexp.MustCompile(`([$#])\{\s*([\w.]+)[^}]*\}`)
	hqlFrom     = regexp.MustCompile(`(?i)^\s*from\s+\w`)
)

func (d java) call(r *run, c *call) *value {
	if c.recv.request {
		return d.ask(r, c)
	}
	if v, ok := d.database(r, c); ok {
		return v
	}
	if c.recv.column {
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

// ask is a call on the request.
func (java) ask(_ *run, c *call) *value {
	name := ""
	if a := c.arg(0); a.whole {
		name = strings.TrimPrefix(a.text, ":")
	}
	switch c.n.Name {
	case "getParameter", "getParameterValues", "getParameterMap", "queryParam", "queryParams", "getQueryString", "getQueryParams", "getQueryParameters", "getParam", "params", "query":
		return fresh("query", name, c.at)
	case "getHeader", "getHeaders", "getHeaderString", "getRequestHeader", "getRequestHeaders", "headers", "getCookies", "getCookie", "cookies":
		return fresh("headers", name, c.at)
	case "pathVariable", "pathVariables", "getPathParameters", "getPathInfo", "getRequestURI", "getRequestURL", "pathParam", "getPath", "path", "getServletPath", "getPathSegments":
		return inPath(fresh("path", name, c.at))
	case "getReader", "getInputStream", "getBody", "bodyToMono", "bodyToFlux", "body", "getBodyAsString", "getBodyAsJson", "getEntityStream", "formData", "getFormParam", "formParam", "getPart", "readEntity":
		return fresh("body", "", c.at)
	case "request", "exchange", "getRequest", "getNativeRequest":
		return &value{request: true}
	}
	return &value{}
}

func (d java) make(r *run, c *call) *value {
	name := c.n.Name
	switch name {
	case "StringBuilder", "StringBuffer":
		return &value{grows: true, labels: c.arg(0).labels, text: c.arg(0).text}
	case "String":
		return c.arg(0)
	case "MapSqlParameterSource", "HashMap", "LinkedHashMap", "TreeMap", "ArrayList", "LinkedList", "HashSet", "LinkedHashSet", "TreeSet", "BeanPropertySqlParameterSource", "SimplePropertySqlParameterSource", "AbstractMap.SimpleEntry":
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
	}
	if k := javaKinds[name]; k != "" {
		return union(c.args...).only(k)
	}
	if r.code.Type(name) == nil {
		return &value{class: name}
	}
	return r.made(c, name)
}

// property is the field a method reads or sets: "name" of getName.
func property(method string, lead ...string) string {
	for _, l := range lead {
		if rest, ok := strings.CutPrefix(method, l); ok && rest != "" && rest[0] >= 'A' && rest[0] <= 'Z' {
			if len(rest) > 1 && rest[1] >= 'A' && rest[1] <= 'Z' {
				return rest
			}
			return strings.ToLower(rest[:1]) + rest[1:]
		}
	}
	return ""
}

// accessor handles methods that nobody has written: those of Lombok and of records.
func (d java) accessor(r *run, c *call) (*value, bool) {
	name := c.n.Name
	has := func(field string) bool {
		if c.recv.field(field) != nil {
			return true
		}
		_, ok := r.attr(c.recv.class, field)
		return ok
	}
	switch len(c.args) {
	case 0:
		if (name == "builder" || name == "newBuilder") && c.recv.static {
			return &value{class: c.recv.class}, true
		}
		if name == "toBuilder" {
			return c.recv, true
		}
		if has(name) && !c.recv.static {
			return r.field(c.recv, name, c.at), true
		}
		p := property(name, "get", "is")
		if p != "" && (has(p) || len(c.recv.labels) > 0 && !javaSame.MatchString(name)) {
			return r.field(c.recv, p, c.at), true
		}
	case 1:
		p := property(name, "set", "with")
		if p == "" && has(name) && c.recv.class != "" {
			p = name
		}
		if p != "" && !c.recv.static && (c.recv.class != "" || len(c.recv.fields) > 0) {
			if !d.put(r, c.recv, p, c.arg(0), c.at) {
				c.recv.set(p, c.arg(0))
			}
			return c.recv, true
		}
	}
	return nil, false
}

func (d java) method(r *run, c *call) *value {
	name, on := c.n.Name, c.on()
	first := c.arg(0)
	free := c.n.X[0] == nil
	static := c.recv.static || free
	switch {
	case name == "append" || name == "insert" && c.recv.grows:
		if c.recv.grows {
			more := first
			if name == "insert" {
				more = c.arg(1)
			}
			c.recv.append(more)
		}
		return c.recv
	case c.recv.grows && name == "toString":
		return &value{labels: c.recv.labels, text: c.recv.text}
	case name == "format" && len(c.args) > 0 && (on == "String" || free), name == "formatted":
		list := c.args
		if name == "formatted" {
			list = append([]*value{c.recv}, list...)
		}
		out := &value{text: javaFormats.ReplaceAllString(list[0].text, "%s")}
		for _, a := range list {
			for _, l := range a.all() {
				out.add(l)
			}
		}
		return out
	case name == "join" && static && len(c.args) > 1:
		if (on == "StringUtils") != c.arg(0).whole {
			return joined(first, c.arg(1).text)
		}
		if len(c.args) == 2 {
			return joined(c.arg(1), first.text)
		}
		return joined(listed(c.args[1:]), first.text)
	case name == "joining":
		return &value{text: first.text, class: "joining"}
	case name == "collect" && first.class == "joining":
		return joined(c.recv, first.text)
	case name == "concat" && !static:
		out := &value{text: c.recv.text}
		for _, l := range c.recv.labels {
			out.add(l)
		}
		out.append(first)
		return out
	case name == "replace" || name == "replaceAll" || name == "replaceFirst":
		if name == "replaceAll" {
			r.note(c.recv, c.at, c.n.Text, false)
		}
		return union(&value{labels: c.recv.labels, text: c.recv.text}, (&value{labels: c.arg(1).labels}))
	}
	if v, ok := d.accessor(r, c); ok {
		return v
	}
	switch {
	case javaCopies.MatchString(name) && len(c.args) > 1:
		return d.copies(r, c)
	case name == "valueOf" && c.recv.static && javaRules.kind(r, c.recv.class) != "", name == "fromString" && on == "UUID", name == "parse" && javaKinds[on] != "":
		return first.only(javaRules.kind(r, on))
	case (name == "valueOf" || name == "from" || name == "fromValue") && c.recv.static && c.recv.class != "String":
		return &value{}
	case name == "parseBoolean" || name == "asBoolean" || name == "toBoolean":
		return union(first, c.recv).only(KindBool)
	case javaNumber.MatchString(name):
		if static {
			return first.only(KindNumber)
		}
		return (&value{labels: c.recv.labels}).only(KindNumber)
	case javaWeak.MatchString(name):
		for _, a := range append([]*value{c.recv}, c.args...) {
			r.note(a, c.at, c.n.Text, true)
		}
		return first
	case name == "matcher" || name == "equals" && len(c.args) == 2:
		for _, a := range c.args {
			r.note(a, c.at, c.n.Text, false)
		}
		return first
	case name == "getOrDefault" || (name == "get" || name == "getFirst" || name == "getString" || name == "path" || name == "remove") && len(c.args) > 0 && !static:
		switch {
		case first.whole && first.text != "":
			v := r.field(c.recv, keyName(first.text), c.at)
			return union(v, &value{labels: c.arg(1).labels})
		case len(first.labels) > 0 && len(c.recv.fields) > 0:
			r.note(first, c.at, c.n.Text, false)
		case len(c.recv.fields) == 0 && len(c.recv.labels) == 0:
			return &value{class: c.recv.class}
		}
		return element(c.recv)
	case javaLooks.MatchString(name):
		weak := slices.ContainsFunc(append([]*value{c.recv}, c.args...), func(v *value) bool { return v.whole && v.text == "" })
		for _, a := range append([]*value{c.recv}, c.args...) {
			r.note(a, c.at, c.n.Text, weak)
		}
		for _, a := range c.args {
			if a.fn != nil {
				r.apply(a.fn, element(c.recv))
			}
		}
		return &value{}
	case javaJudged.MatchString(name):
		for _, a := range c.args {
			r.note(a.only(""), c.at, c.n.Text, false)
		}
		if strings.HasPrefix(name, "is") {
			return &value{}
		}
		return first
	case name == "keySet":
		return &value{labels: c.recv.labels}
	case name == "getKey":
		return &value{labels: c.recv.labels}
	case name == "add" || name == "addAll" || name == "offer" || name == "push" || name == "addLast" || name == "addFirst" || name == "putAll":
		for _, a := range c.args {
			switch name {
			case "putAll":
				for k, f := range a.fields {
					c.recv.set(k, f)
				}
				for _, l := range a.labels {
					c.recv.add(l)
				}
			case "addAll":
				c.recv.put(element(a))
			default:
				c.recv.put(a)
			}
		}
		return &value{}
	case (name == "put" || name == "addValue" || name == "set" || name == "putIfAbsent") && len(c.args) > 1:
		if first.whole {
			c.recv.set(keyName(first.text), c.arg(1))
		} else {
			c.recv.put(c.arg(1))
		}
		return c.recv
	case static && (name == "of" || name == "entry" || name == "singletonMap") && len(c.args) > 1 && (on == "Map" || on == "ImmutableMap" || on == "Collections" || on == "Params"):
		out := &value{}
		for i := 0; i+1 < len(c.args); i += 2 {
			if k := c.args[i]; k.whole {
				out.set(k.text, c.args[i+1])
			} else {
				out.put(c.args[i+1])
			}
		}
		return out
	case name == "ofEntries":
		out := &value{}
		for _, a := range c.args {
			for k, f := range a.fields {
				out.set(k, f)
			}
		}
		return out
	case static && javaSameFn.MatchString(name) && len(c.args) > 0:
		if (on == "List" || on == "Set" || on == "Arrays" || on == "Stream" || strings.HasPrefix(on, "Immutable") || strings.HasPrefix(name, "singleton")) && (len(c.args) > 1 || name != "copyOf" && len(first.labels)+len(first.fields) > 0 && (len(first.fields) == 0 || first.class != "")) {
			return listed(c.args)
		}
		return first
	case name == "or" || name == "orElse" || name == "defaultIfEmpty":
		return union(c.recv, first)
	case name == "orElseGet" || name == "switchIfEmpty":
		return union(c.recv, r.apply(first.fn))
	case first.fn != nil || c.arg(1).fn != nil:
		return d.callbacks(r, c)
	case javaSame.MatchString(name) && !static:
		return c.recv
	case len(c.args) == 1 && c.declared != nil && len(r.fields(c.declared.Returns)) > 0 && len(first.all()) > 0: // MapStruct
		return r.copied(first, c.declared.Returns)
	case len(c.args) == 2 && c.declared != nil && slices.ContainsFunc(c.declared.Params, func(p Param) bool { return marked(p.Marks, "MappingTarget") != nil }):
		return d.copies(r, c)
	}
	return &value{}
}

// listed is a list of values.
func listed(list []*value) *value {
	out := &value{}
	for i, a := range list {
		out.set("#"+strconv.Itoa(i), a)
	}
	return out
}

// copies takes the fields of one object to another one, or to a new one of a class.
func (d java) copies(r *run, c *call) *value {
	from, to := c.arg(0), c.arg(1)
	if to.static {
		return r.copied(from, to.class)
	}
	if len(from.all()) == 0 {
		from, to = to, from
	}
	if to.class == "" {
		return &value{}
	}
	got := r.copied(from, to.class)
	for _, k := range got.keys() {
		if !d.put(r, to, k, got.fields[k], c.at) {
			to.set(k, got.fields[k])
		}
	}
	for _, l := range got.labels {
		if to.loaded {
			r.change(to, "[]", &value{labels: got.labels}, c.at)
			break
		}
		to.add(l)
	}
	return to
}

// callbacks runs the functions a library is given with what they are given there.
func (java) callbacks(r *run, c *call) *value {
	name := c.n.Name
	list := c.recv.field("[]") != nil || c.recv.field("#0") != nil
	with := c.recv
	if list {
		with = element(c.recv)
	}
	if c.recv.static || c.n.X[0] == nil { // execute(() -> …)
		with = &value{}
		if c.arg(0).fn == nil {
			with = c.arg(0)
		}
	}
	got := &value{}
	for _, a := range c.args {
		if a.fn != nil {
			got = union(got, r.apply(a.fn, with, with))
		}
	}
	switch name {
	case "map", "flatMap", "mapToObj", "handle", "thenApply", "transform":
		if list && name != "flatMap" {
			out := &value{}
			out.put(got)
			return out
		}
		return got
	case "filter", "peek", "sorted", "doOnNext", "removeIf", "toList", "collect", "takeWhile", "dropWhile", "tap":
		return c.recv
	case "forEach", "ifPresent", "ifPresentOrElse", "anyMatch", "allMatch", "noneMatch":
		return &value{}
	}
	return got
}

// repository is the record a class is for that reads and writes them, or "".
func (java) repository(r *run, class string) string {
	for range 4 {
		t := r.code.Type(class)
		if t == nil {
			return ""
		}
		for _, b := range t.Bases {
			if m := javaRepo.FindStringSubmatch(b); m != nil && len(m[1]) > 1 {
				return m[1]
			}
		}
		if len(t.Bases) == 0 {
			return ""
		}
		class, _, _ = strings.Cut(t.Bases[0], "<")
	}
	return ""
}

// database handles calls that end in SQL.
func (d java) database(r *run, c *call) (*value, bool) {
	name, on := c.n.Name, c.on()
	first := c.arg(0)
	if c.n.Op == Make {
		return nil, false
	}
	if c.recv.statement != "" {
		return d.bound(r, c), true
	}
	if v, ok := d.batis(r, c); ok {
		return v, true
	}
	rest := c.args[min(1, len(c.args)):]
	class := c.recv.class
	switch {
	case name == "createStatement" && len(first.all()) == 0:
		return &value{verb: "cursor"}, true
	case (name == "prepareStatement" || name == "prepareCall") && len(c.args) > 0:
		v, _ := r.statement(c, first, nil, true)
		return v, true
	case javaCreates.MatchString(name) && len(c.args) > 0 && (first.text != "" || len(first.labels) > 0):
		text := *first
		if hqlFrom.MatchString(text.text) {
			text.text = "SELECT * " + text.text
		}
		v, _ := r.statement(c, &text, nil, true)
		if of := c.arg(1); of.static {
			v.row = of.class
		}
		return v, true
	case javaCreates.MatchString(name) || name == "getCriteriaBuilder":
		return &value{}, true
	}
	jdbc := javaJDBC.MatchString(class) || class == "Statement"
	if jdbc && strings.HasPrefix(name, "get") && len(c.args) == 0 {
		return &value{class: "JdbcTemplate"}, true
	}
	if javaAsks.MatchString(name) && len(c.args) > 0 && !first.static && (jdbc || first.text != "" || c.recv.verb == "cursor") {
		if v, ok := r.statement(c, first, nil, jdbc || c.recv.verb == "cursor" || class == "" && javaBase.MatchString(on)); ok {
			for _, a := range rest {
				if a.fn != nil {
					r.apply(a.fn, &value{statement: v.statement}, &value{})
					continue
				}
				r.emit(a, c.at, false, v.statement)
			}
			return v, true
		}
	}
	if javaManager.MatchString(class) || class == "" && javaMgrName.MatchString(on) || strings.HasSuffix(name, "OrUpdate") && len(c.args) == 1 {
		switch {
		case name == "flush" || name == "commit":
			r.save(c.at)
			return &value{}, true
		case javaStores.MatchString(name) && len(c.args) > 0:
			return d.stored(r, c, "")
		case javaFinds.MatchString(name) && first.static:
			for _, a := range rest {
				r.emit(a, c.at, false, "reads "+first.class)
			}
			return &value{class: first.class, row: first.class, loaded: true}, true
		}
	}
	if (name == "persist" || name == "persistAndFlush") && len(c.args) == 0 && r.extends(class, "PanacheEntity", "PanacheEntityBase") { // it saves itself
		c.args = []*value{c.recv}
		return d.stored(r, c, class)
	}
	of := d.repository(r, class)
	if of == "" && c.recv.static && r.extends(class, "PanacheEntity", "PanacheEntityBase") {
		of = class
	}
	if of == "" {
		return nil, false
	}
	switch {
	case name == "flush":
		r.save(c.at)
		return &value{}, true
	case javaStores.MatchString(name) && len(c.args) > 0:
		return d.stored(r, c, of)
	case c.declared != nil && marked(c.declared.Marks, "Query", "NativeQuery") != nil:
		text := argument(marked(c.declared.Marks, "Query", "NativeQuery"), "value")
		if hqlFrom.MatchString(text) {
			text = "SELECT * " + text
		}
		what := either(effects(text), "reads "+of)
		for _, a := range c.args {
			r.emit(a, c.at, false, what)
		}
		return &value{class: of, row: of, loaded: true}, true
	case javaRepoRe.MatchString(name):
		verb := "reads "
		if strings.HasPrefix(name, "delete") || strings.HasPrefix(name, "remove") {
			verb = "deletes "
		}
		for i, a := range c.args {
			switch {
			case a.fn != nil: // a condition put together by a function
				got := r.apply(a.fn, &value{column: true}, &value{column: true}, &value{column: true})
				r.emit(got, c.at, false, verb+of)
			case i == 0 && a.text != "" && c.declared == nil && strings.ContainsAny(a.text, " =") && len(a.labels) > 0: // Panache
				r.emit(a, c.at, true, verb+of)
			default:
				r.emit(a, c.at, false, verb+of)
			}
		}
		if strings.HasPrefix(name, "count") || strings.HasPrefix(name, "exists") {
			return &value{}, true
		}
		return &value{class: of, row: of, loaded: true}, true
	}
	return nil, false
}

// stored is a record, or a list of them, that is written.
func (java) stored(r *run, c *call, class string) (*value, bool) {
	what := c.args[len(c.args)-1]
	for _, a := range c.args {
		if a.class != "" && !a.static && javaKinds[a.class] == "" {
			what = a
			break
		}
	}
	if what.class == "" && class == "" {
		what = element(what)
	}
	if what.static || what.loaded && len(what.all()) == 0 {
		r.save(c.at)
		return what, true
	}
	name := either(class, what.class)
	if name == "" {
		return nil, false
	}
	if what.loaded {
		r.save(c.at)
	}
	r.store(what, c.at, name)
	return &value{class: name, row: name, loaded: true}, true
}

// bound gives values to a statement, or runs it.
func (java) bound(r *run, c *call) *value {
	name := c.n.Name
	same := &value{statement: c.recv.statement, row: c.recv.row}
	switch {
	case javaLimits.MatchString(name):
		return same
	case javaBinds.MatchString(name) || len(c.args) > 0 && (strings.HasPrefix(name, "execute") || name == "update" || name == "values"):
		for i, a := range c.args {
			if i == 0 && len(c.args) > 1 {
				continue // its place or name
			}
			r.emit(a, c.at, false, c.recv.statement)
		}
		return same
	case strings.HasPrefix(name, "get") || name == "uniqueResult" || name == "list" || name == "stream" || name == "optional" || name == "single" || strings.HasPrefix(name, "uniqueResult"):
		if c.recv.row == "" {
			return &value{}
		}
		return &value{class: c.recv.row, row: c.recv.row, loaded: true}
	}
	return same
}

// batis runs a method of an interface above which its SQL stands.
func (java) batis(r *run, c *call) (*value, bool) {
	if c.declared == nil {
		return nil, false
	}
	m := marked(c.declared.Marks, "Select", "Insert", "Update", "Delete")
	if m == nil {
		return nil, false
	}
	var parts []string
	for _, x := range m.X {
		if x != nil && x.Op == Entry && len(x.X) > 0 {
			if x.Name != "value" {
				continue
			}
			x = x.X[0]
		}
		if x == nil {
			continue
		}
		for _, y := range append([]*Node{x}, x.X...) {
			if y != nil {
				parts = append(parts, r.eval(y, c.env).text)
			}
		}
	}
	text := strings.Join(parts, " ")
	what := either(effects(javaBatis.ReplaceAllString(text, "?")), unknownSQL)
	for _, use := range javaBatis.FindAllStringSubmatch(text, -1) {
		path := strings.Split(use[2], ".")
		for i, p := range c.declared.Params {
			if i >= len(c.args) {
				break
			}
			named := p.Target.Name
			if q := marked(p.Marks, "Param"); q != nil {
				named = either(argument(q, "value"), named)
			}
			v, way := c.args[i], path
			switch {
			case named == path[0]:
				way = path[1:]
			case len(c.declared.Params) > 1:
				continue
			case v.fields == nil:
				way = nil
			}
			for _, f := range way {
				v = r.field(v, f, c.at)
			}
			r.emit(v, c.at, use[1] == "$", what)
		}
	}
	return &value{}, true
}
