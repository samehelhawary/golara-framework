// Package expr is the expression language of Katana templates rendered
// at run time (package katana/dynamic): a parser and an evaluator that
// work on plain data, without reflection and without access to anything
// the caller does not pass in.
//
// The syntax is the subset of Go that compiled Katana templates use,
// with a few forms of the source framework's templates:
//
//	user.name  user["name"]  items[0]   field and index access (-> works as .)
//	"text"  'text'  `raw`  12  1.5  true  false  nil (null)
//	[1, 2, 3]  ['k' => v]  {title: "Hi", "other key": 2}
//	!  not  -  *  /  %  +  -  ==  !=  ===  !==  <  <=  >  >=  &&  and  ||  or
//	cond ? a : b   a ?: b   a ?? b   (…)
//	upper(name)  date("Y-m-d", post.created)  count(items)
//
// Variables may be written with a leading $ ($user is user). + adds
// numbers and concatenates when either side is a string. As in Go,
// dividing two integers truncates (7 / 2 is 3); write 7.0 / 2 or
// float(x) / 2 for a fraction. Only named functions can be called, and
// the methods of a component's attribute bag and slots
// (attributes.Merge("class", "btn"), slot.isEmpty(); see [Methods]):
// methods of other Go values cannot.
//
// Values are maps (map[string]any and maps of basic types keyed by
// string), slices ([]any and slices of basic types), strings, numbers,
// bools, nil, katana.HTML, time.Time, json.Number and values that
// implement [katana.RuntimeValue]. Reading a field looks up a map key
// (a key written with a leading capital also finds the same key with a
// lower-case first letter, so post.Title reads {"title": …}) or calls
// KatanaField. A missing map key is nil; an undefined variable, a
// missing RuntimeValue field, an index out of range and a field of nil
// are errors, except inside isset(), empty(), default() and on the left
// of ??, where they are nil.
//
// An [Env] provides the variables and the functions. Functions are
// [Func] values; [FuncOf] adapts ordinary Go functions of a fixed set of
// shapes. The built-in functions ([Builtins]) are pure: none reads
// files, the environment or configuration.
package expr
