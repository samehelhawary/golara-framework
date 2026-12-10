package katana

// Loop is the $loop variable of @foreach and @forelse (written loop in
// Katana templates): the position of the current iteration. Count is -1
// when the length is unknown (an iterator), and then Remaining is -1 and
// Last is false.
type Loop struct {
	Index     int  // 0-based position
	Iteration int  // 1-based position
	Remaining int  // iterations left after this one
	Count     int  // total iterations, -1 when unknown
	First     bool // the first iteration
	Last      bool // the last iteration
	Even      bool // Iteration is even
	Odd       bool // Iteration is odd
	Depth     int  // nesting level, 1 for the outermost loop
	Parent    *Loop
}

// Next advances l to its next iteration; generated code calls it first
// thing in each iteration.
func (l *Loop) Next() {
	l.Iteration++
	l.Index = l.Iteration - 1
	l.First = l.Iteration == 1
	l.Odd = l.Iteration%2 == 1
	l.Even = !l.Odd
	if l.Count >= 0 {
		l.Remaining = l.Count - l.Iteration
		l.Last = l.Iteration == l.Count
	}
}

// loopStack keeps the loops of a render; the first few live inline so
// templates nesting at most four loops allocate none.
type loopStack struct {
	inline [4]Loop
	extra  []*Loop
	depth  int
}

func (s *loopStack) reset() {
	s.depth = 0
	s.extra = s.extra[:0]
}

// PushLoop starts a loop of count iterations (-1 when unknown) nested in
// the current one and returns it; end it with PopLoop.
func (w *Writer) PushLoop(count int) *Loop {
	s := &w.loops
	var parent *Loop
	if s.depth > 0 {
		parent = s.at(s.depth - 1)
	}
	var l *Loop
	if s.depth < len(s.inline) {
		l = &s.inline[s.depth]
	} else {
		l = new(Loop)
		s.extra = append(s.extra, l)
	}
	s.depth++
	remaining := count
	*l = Loop{Count: count, Remaining: remaining, Depth: s.depth, Parent: parent, Even: true}
	if count < 0 {
		l.Remaining = -1
	}
	return l
}

// PopLoop ends the innermost loop.
func (w *Writer) PopLoop() {
	s := &w.loops
	if s.depth == 0 {
		return
	}
	s.depth--
	if s.depth >= len(s.inline) {
		s.extra = s.extra[:len(s.extra)-1]
	}
}

func (s *loopStack) at(i int) *Loop {
	if i < len(s.inline) {
		return &s.inline[i]
	}
	return s.extra[i-len(s.inline)]
}
