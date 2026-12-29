A module is JavaScript (an ES module) that exports three functions. It runs in a sandbox without files, network or imports; console.log goes to the log of module_test.

info() returns {name, tag, description, libraries}. The name and the description are for people who choose modules from a list: say in plain words what they will see, for example "Kafka through kafkakit" and "Shows every topic this service reads and leads to the code that handles its messages." The tag is a word of at most 12 characters shown next to the routes, such as kafka, cron, job.

interests() says which places to look for:
- calls: [{pkg, recv, name}] calls of these functions. pkg is the import path; recv is the type a method belongs to, without *, and is left out for functions. For a method of an interface, recv is the interface.
- callsWith: ["import/path.Type", "*import/path.Type"] calls of any function with a parameter of this type, for generated functions with unknown names.
- literals: ["import/path.Type"] struct literals of these types.
- tables: true with handler: maps from strings to handlers.
- handler: {interface, method, params}: what a handler looks like if it may be wrapped in middleware, such as {interface: "net/http.Handler", method: "ServeHTTP", params: ["net/http.ResponseWriter", "*net/http.Request"]}.
- constants: a suffix; string constants of the called function's package whose names end with it are added to the fact.

detect({facts}) gets one fact per place, in the order of the code, and returns the entry points. A fact has:
- id, kind ("call", "literal" or "table"), at {path, line, col}, in (the function around it)
- call {func {pkg, recv, name}, args}, or type and fields {Name: value}, or key and value
- within: the calls in whose function literals this place is, for prefixes of groups; in PHP also those before it in Route::a()->b(), and call.then has those after it
- constants {name: value}
- decorates, for a decorator of Python: the function or class (class: true) below it; in is then the class around that function
A value has id, text (as in the code), const (the value of a string constant, if known), type, param (the type of the parameter), methods (what an interface parameter requires), items (the values of a slice literal), call (Python: {func, args, named, on} of a value that is a call, such as Orders.as_view(), where on is Orders).

An entry point is {fact: fact.id, label, run}. The label is what people recognize: "consume orders.created", "cron @daily cleanup". Use const if there is one, otherwise text. run says what is started:
- {value: v.id}: the function that this value is, such as a method value, a function literal, or a function wrapped by middleware
- {value: v.id, method: "Handle"}: this method of the value; if only an interface is known, of the type in the repository that implements it, if there is just one
- {types: ["App\\Http\\Orders"], method: "show"}: a class that the code names in a string, in PHP; the likeliest name first
- with optional: true nothing is said if the class has no such method; with unless: "post" it is no entry point if the class has that method
- {around: true}: the function around the place, for loops that read messages
Which declaration that is, rabbithole finds out by itself.

If a library is hidden behind a wrapper of the repository, the handler is not visible where the library is called. Then look for the calls of the wrapper: there the topic and the handler are arguments.
