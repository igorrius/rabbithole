// Package entries describes how a module finds entry points: places where a
// library starts code of the repository, such as HTTP handlers. A module never
// sees the code. It says what it is interested in, gets facts about those places
// and returns what it has recognized. All types can be sent as JSON.
package entries

// Version of the facts. It changes when their meaning does.
const Version = 1

// Module finds entry points of one kind.
type Module interface {
	Info() Info
	Interests() Interests
	// Detect returns the entry points among the facts, which are those the module
	// has asked for, in the order of the code.
	Detect(Facts) ([]Found, error)
}

// Info describes a module to people.
type Info struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Tag         string   `json:"tag"` // short, shown next to its routes
	Description string   `json:"description"`
	Libraries   []string `json:"libraries"`
	// Languages the module is for, by the IDs of package lang; none means Go.
	Languages []string `json:"languages,omitempty"`
}

// For reports whether a module is for a language.
func (i Info) For(language string) bool {
	if len(i.Languages) == 0 {
		return language == "go"
	}
	for _, l := range i.Languages {
		if l == language {
			return true
		}
	}
	return false
}

// Func names a function. Recv is the type a method belongs to, without "*". In
// TypeScript and JavaScript Pkg is the module it is imported from, such as
// "react-router", and Recv the function of that module that has made the value
// whose method it is: "default" for app.get of app = express().
type Func struct {
	Pkg  string `json:"pkg"`
	Recv string `json:"recv,omitempty"`
	Name string `json:"name"`
}

// Interests say which places of the code a module wants to know about. Types are
// written as "import/path.Name", pointers as "*import/path.Name".
type Interests struct {
	// Calls of these functions. In Python one with only a Name asks for the calls of a
	// method with that name on what is not known, such as a parameter; their Func has only
	// the Name too.
	Calls []Func `json:"calls,omitempty"`
	// CallsWith are calls of functions that have a parameter of one of these types.
	CallsWith []string `json:"callsWith,omitempty"`
	// Literals of these struct types.
	Literals []string `json:"literals,omitempty"`
	// Tables asks for maps from strings to handlers, filled in a literal or by assignment.
	Tables bool `json:"tables,omitempty"`
	// Handler describes what a handler looks like, if it is not just any function.
	Handler *Handler `json:"handler,omitempty"`
	// Constants of the package of the called function with this suffix are added to the fact.
	Constants string `json:"constants,omitempty"`
	// Elements of these components, such as <Route> (TypeScript and JavaScript).
	Elements []Func `json:"elements,omitempty"`
	// Mounts asks for the places where functions with routes are mounted (Rust).
	Mounts bool `json:"mounts,omitempty"`
}

// Handler is a value of an interface, or a function whose first parameters have
// these types. Both may be wrapped in calls, as middleware does.
type Handler struct {
	Interface string   `json:"interface"`
	Method    string   `json:"method"` // of the interface: what runs
	Params    []string `json:"params"`
}

// Facts about the code.
type Facts struct {
	Version int    `json:"version"`
	Facts   []Fact `json:"facts"`
}

// FactKind tells which interest a fact answers.
type FactKind string

const (
	FactCall    FactKind = "call"
	FactLiteral FactKind = "literal"
	FactTable   FactKind = "table"
	FactElement FactKind = "element" // Type is the component, Fields its attributes
	// FactMount: the function Value.Origin is mounted here, below the prefixes of Within, and
	// belongs to the function Part, if there is one (Rust).
	FactMount FactKind = "mount"
)

// Fact is one place in the code.
type Fact struct {
	ID   string   `json:"id"`
	Kind FactKind `json:"kind"`
	At   Place    `json:"at"`
	In   string   `json:"in,omitempty"` // the function around it; for a decorator of Python the class
	Call *Call    `json:"call,omitempty"`
	// Type and Fields of a literal.
	Type   string           `json:"type,omitempty"`
	Fields map[string]Value `json:"fields,omitempty"`
	// Key and Value of a table; Key also of a route of Rust: its path.
	Key   *Value `json:"key,omitempty"`
	Value *Value `json:"value,omitempty"`
	// Within are the calls in whose function literals this place is, the outermost
	// first, as far as the module is interested in them. For Java and C#
	// they are the annotations of the classes around it, or the groups of a path;
	// for PHP also the calls before it in the same expression; for Python the calls
	// in whose arguments it is; for Rust the calls that give a prefix, such as scope("/x"),
	// with the prefix as their argument.
	Within []Call `json:"within,omitempty"`
	// Constants by name, see Interests.
	Constants map[string]string `json:"constants,omitempty"`
	// Parent is the ID of the element of interest this one is in.
	Parent string `json:"parent,omitempty"`
	// Decorates is the function a decorator call stands above, as @app.get("/x") in
	// Python; its ID is that of the name. It may be a class, see Value.Class.
	Decorates *Value `json:"decorates,omitempty"`
	// Part is the list this place is in, if a name was given to it, as Value.Origin (Python).
	// In Rust it is the function that returns the route or registers it on a parameter.
	Part string `json:"part,omitempty"`
}

// Place in the code; lines and columns start at 1.
type Place struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
}

// Call of a function.
type Call struct {
	Func Func    `json:"func"`
	Args []Value `json:"args"`
	// Named are arguments given by name, as in Python: methods=["POST"].
	Named map[string]Value `json:"named,omitempty"`
	// Then are the calls made on its result in the same expression, as far as the
	// module is interested in them: only(…) of Route::resource(…)->only(…) in PHP.
	Then []Call `json:"then,omitempty"`
	// On is what a method is called on: Orders of Orders.as_view("orders"). So far for Python.
	On *Value `json:"on,omitempty"`
}

// Value is an expression.
type Value struct {
	ID   string `json:"id"`
	Text string `json:"text"` // as in the code
	// Const is the value of a string constant.
	Const *string `json:"const,omitempty"`
	Type  string  `json:"type,omitempty"`
	// Items of a slice literal, an array or a list of elements.
	Items []Value `json:"items,omitempty"`
	// Fields of an object literal (TypeScript and JavaScript).
	Fields map[string]Value `json:"fields,omitempty"`
	// Param is the type of the parameter, and Methods what it requires if it is an interface.
	Param   string   `json:"param,omitempty"`
	Methods []string `json:"methods,omitempty"`
	// Call is what a call is made of, also of a name that was given its result in the same
	// file. Func has only a Name if it is not known where the function comes from, and not
	// even that for the result of another call. So far for Python.
	Call *Call `json:"call,omitempty"`
	// Class: it is the name of a class that is decorated (Python).
	Class bool `json:"class,omitempty"`
	// Origin is where the object was made that a name stands for, also in another file: the
	// ID of a call or of a list. For an attribute of such an object, as router.urls, it is
	// that of the object, and for a module of the repository, also one named in a string as
	// "shop.urls", the path of its file (Python). In Rust it is the name of a function.
	Origin string `json:"origin,omitempty"`
}

// String is the value of a constant, otherwise the code.
func (v Value) String() string {
	if v.Const != nil {
		return *v.Const
	}
	return v.Text
}

// Found is an entry point.
type Found struct {
	Fact  string `json:"fact"`  // ID of the place that registers it
	Label string `json:"label"` // such as "GET /orders"
	Run   Run    `json:"run"`
}

// Run says what is started. Which declaration that is, is found out by the
// analyzer, which knows the types.
type Run struct {
	// Value is the ID of an expression: a function, or a handler of the module's kind.
	Value string `json:"value,omitempty"`
	// Method of the value runs, not the value itself.
	Method string `json:"method,omitempty"`
	// Types are qualified names of a class written in a string, which no server
	// understands, the likeliest first. Of the last also its end is enough if only one
	// class of the repository has it.
	Types []string `json:"types,omitempty"`
	// Optional: the type may well not have the method, and then nothing is missing.
	Optional bool `json:"optional,omitempty"`
	// Unless names a method. If the class has it, that one runs instead of the library's,
	// which would have called Method.
	Unless string `json:"unless,omitempty"`
	// Around: the function around the fact runs, such as a loop that reads messages.
	Around bool `json:"around,omitempty"`
}
