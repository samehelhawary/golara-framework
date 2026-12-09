package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func appendStage(s string) Stage[string] {
	return func(ctx context.Context, v string, next Next[string]) (string, error) {
		return next(ctx, v+s)
	}
}

func TestBasicUsage(t *testing.T) {
	// Source: PipelineTest::testPipelineBasicUsage, testPipelineUsageWithCallable
	var seen []string
	one := func(ctx context.Context, v string, next Next[string]) (string, error) {
		seen = append(seen, "one:"+v)
		return next(ctx, v)
	}
	two := func(ctx context.Context, v string, next Next[string]) (string, error) {
		seen = append(seen, "two:"+v)
		return next(ctx, v)
	}
	out, err := New[string]().Through(one, two).Then(context.Background(), "foo", func(_ context.Context, v string) (string, error) {
		return v, nil
	})
	if err != nil || out != "foo" || strings.Join(seen, ",") != "one:foo,two:foo" {
		t.Fatalf("out=%q err=%v seen=%v", out, err, seen)
	}
}

func TestPipeAndThroughOverwrite(t *testing.T) {
	// Source: PipelineTest::testPipelineUsageWithPipe, testPipelineThroughMethodOverwritesPreviouslySetAndAppendedPipes
	p := New[string]().Through(appendStage("a")).Pipe(appendStage("b"))
	out, _ := p.ThenReturn(context.Background(), "")
	if out != "ab" {
		t.Errorf("pipe: got %q", out)
	}
	p.Through(appendStage("c"))
	out, _ = p.ThenReturn(context.Background(), "")
	if out != "c" {
		t.Errorf("through should overwrite: got %q", out)
	}
}

func TestThenNotCalledWhenStageReturns(t *testing.T) {
	// Source: PipelineTest::testThenMethodIsNotCalledIfThePipeReturns
	stop := func(_ context.Context, v string, _ Next[string]) (string, error) { return "stopped", nil }
	called := false
	out, err := New[string]().Through(stop).Then(context.Background(), "x", func(_ context.Context, v string) (string, error) {
		called = true
		return v, nil
	})
	if called || out != "stopped" || err != nil {
		t.Errorf("called=%v out=%q err=%v", called, out, err)
	}
}

func TestThenInputValue(t *testing.T) {
	// Source: PipelineTest::testThenMethodInputValue, testPipelineThenReturnMethodRunsPipelineThenReturnsPassable
	out, _ := New[string]().Through(appendStage("-1"), appendStage("-2")).Then(context.Background(), "in",
		func(_ context.Context, v string) (string, error) { return "dest(" + v + ")", nil })
	if out != "dest(in-1-2)" {
		t.Errorf("got %q", out)
	}
	ret, _ := New[string]().Through(appendStage("!")).ThenReturn(context.Background(), "hi")
	if ret != "hi!" {
		t.Errorf("ThenReturn got %q", ret)
	}
}

func TestConditionable(t *testing.T) {
	// Source: PipelineTest::testPipelineConditionable
	p := New[string]().
		When(true, func(p *Pipeline[string]) { p.Pipe(appendStage("w")) }).
		When(false, func(p *Pipeline[string]) { p.Pipe(appendStage("x")) }).
		Unless(false, func(p *Pipeline[string]) { p.Pipe(appendStage("u")) }).
		Unless(true, func(p *Pipeline[string]) { p.Pipe(appendStage("y")) })
	out, _ := p.ThenReturn(context.Background(), "")
	if out != "wu" {
		t.Errorf("got %q", out)
	}
}

func TestFinally(t *testing.T) {
	// Source: PipelineTest::testPipelineFinally, testPipelineFinallyMethodWhenChainIsStopped, testPipelineFinallyOrder
	var order []string
	stop := func(_ context.Context, v string, _ Next[string]) (string, error) { return "", nil }
	_, _ = New[string]().Through(stop).
		Finally(func(_ context.Context, v string, err error) { order = append(order, "f1:"+v) }).
		Finally(func(_ context.Context, v string, err error) { order = append(order, "f2:"+v) }).
		ThenReturn(context.Background(), "foo")
	if strings.Join(order, ",") != "f1:foo,f2:foo" {
		t.Errorf("order = %v", order)
	}
}

func TestFinallyWhenErrorOrPanic(t *testing.T) {
	// Source: PipelineTest::testPipelineFinallyWhenExceptionOccurs
	boom := errors.New("boom")
	var gotErr error
	fail := func(_ context.Context, v string, _ Next[string]) (string, error) { return "", boom }
	_, err := New[string]().Through(fail).
		Finally(func(_ context.Context, _ string, err error) { gotErr = err }).
		ThenReturn(context.Background(), "x")
	if !errors.Is(err, boom) || !errors.Is(gotErr, boom) {
		t.Errorf("err=%v finally saw %v", err, gotErr)
	}

	ran := false
	defer func() {
		if recover() == nil || !ran {
			t.Errorf("panic should propagate after finally (ran=%v)", ran)
		}
	}()
	panicker := func(context.Context, string, Next[string]) (string, error) { panic("bad") }
	_, _ = New[string]().Through(panicker).
		Finally(func(context.Context, string, error) { ran = true }).
		ThenReturn(context.Background(), "x")
}

func BenchmarkPipeline3(b *testing.B) {
	b.ReportAllocs()
	p := New[int]()
	inc := func(ctx context.Context, v int, next Next[int]) (int, error) { return next(ctx, v+1) }
	p.Through(inc, inc, inc)
	ctx := context.Background()
	for b.Loop() {
		_, _ = p.ThenReturn(ctx, 0)
	}
}
