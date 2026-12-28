// Package inputs follows what a request brings through code that is known by its syntax
// only. The code comes in the form of this file, which is the same for all languages;
// package syntax makes it. What the functions of a language and its libraries do with a
// value is said in a file per language. Where a call leads is asked of the call graph.
//
// It runs the functions a handler calls, with values of which nothing but their origin is
// known. What it does not understand yields nothing: a way that is shown is there, but not
// every way is shown.
package inputs

// Op says what a node is.
type Op uint8

// What the children (X) are is said for each.
const (
	Nothing  Op = iota // X are looked at, the result is of no interest
	Const              // Text is the constant
	Var                // Name
	Class              // Name of a type, used as a value
	Field              // Name of X[0]
	Elem               // X[0] at X[1]; without X[1] a new element at the end
	Concat             // a text made of X
	Math               // a number made of X
	Either             // one of X
	Compare            // Text compares X; Weak if only with nothing
	Convert            // X[0] can only be Kind now
	Call               // Name is called on X[0], which may be nil, with the others
	Make               // like Call, Name is a type
	Template           // Name`…`: Text has a %s for each of X
	Object             // X are of Entry
	Entry              // Name, "" if not known, and X[0]; Text is all of it
	List               // of X
	Spread             // all that is in X[0]
	Function           // Fn, as a value
	Assign             // X[1] to X[0]
	Pattern            // as a target: X are of Entry, whose X[1] is the default; "#1" is by place, "..." the rest
	If                 // X[0], then X[1], else X[2]; each may be nil
	Loop               // over X[0], each of which is X[1], runs X[2]
	Return             // X[0]
	Stop               // what follows is not reached
	Block              // X, one after the other
	Each               // a list of X[3], for each X[1] of X[0] for which X[2] holds
	With               // X[0] with the entries of X[1]
)

// Node is a piece of code.
type Node struct {
	Op               Op
	Name, Text, Kind string
	Weak             bool
	// New: a Var that is declared here; Text is its type. One whose Kind is "class" is the
	// class of the object.
	New bool
	X   []*Node
	Fn  *Func
	// Line and Off are where it begins; for a call, Line and Col are those of its name.
	Line, Col, Off int
}

// Func is a function, with a name or without.
type Func struct {
	Path string
	// Class it is a method of.
	Class      string
	Name       string
	Params     []Param
	Body       *Node
	Start, End int
	// Marks are the annotations, attributes or decorators above it, as calls.
	Marks []*Node
	// Returns is the type of its result, where that is declared.
	Returns string
	// Extends: it is called on its first parameter.
	Extends bool
}

// Param of a function. In languages with classes of fields, "[]T" is the type of any list
// of T, and what else is around a type is left out.
type Param struct {
	Target  *Node // a Var or a Pattern
	Type    string
	Default *Node
	Rest    bool
	Keys    bool // it gets the arguments given by a name no other one has
	Marks   []*Node
}

// Type is a class as far as its fields matter.
type Type struct {
	Path, Name string
	Fields     []Attr
	Marks      []*Node
	// Bases are what it is made from, with their arguments: "Repository<Order,Long>".
	Bases []string
	Enum  bool
	// Built: it has a constructor of its own.
	Built bool
}

// Attr is a field of a class.
type Attr struct {
	Name, Type string
	Marks      []*Node
	Default    *Node
	Text       string // all of it
	Path       string
	Open       bool // others can set it
}

// File is what is known of one.
type File struct {
	Path  string
	Funcs []*Func
	// Globals are constants by name, those of a class as "Class::NAME".
	Globals map[string]*Node
	// Parents of the classes of a file: the last part of the name, or "".
	Parents map[string]string
	// Types by name, in languages where fields are declared.
	Types map[string]*Type
}

// Pos is a place in the code.
type Pos struct {
	Path      string
	Line, Off int
}

// Check looks at a value.
type Check struct {
	Pos
	Text string
	Weak bool // only whether there is any
}

// Flow is the way of a value into SQL; see analyzer.Flow.
type Flow struct {
	Name, Kind, SQL     string
	Text, Ruled, InPath bool
	Steps               []Pos
	Checks              []Check
}

// Code answers what is written elsewhere.
type Code interface {
	// Callees returns what a call leads to, as far as it is in the repository.
	Callees(path string, line, col int) []*Func
	// Parent returns the class a class extends, by the last part of the names.
	Parent(class string) (string, bool)
	// Method returns a method of a class by name, or nil.
	Method(class, name string) *Func
	// Global returns a constant of a file, or nil.
	Global(path, name string) *Node
	// Type returns a class by the last part of its name, or nil.
	Type(name string) *Type
	// Derived returns the class that is made from another one for a type, such as the
	// validator of an order, or "".
	Derived(base, arg string) string
}

// Kinds of values that cannot be any text, as people read them.
const (
	KindNumber = "number"
	KindBool   = "yes or no"
	KindDate   = "date"
	KindID     = "UUID"
	KindQuoted = "quoted"
	KindChoice = "one of a list"
)
