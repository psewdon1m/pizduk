package adapters

import (
	"bytes"
	"context"
	"testing"
)

func TestLineForwarderEmitsCompleteLinesAndFlushesRemainder(t *testing.T) {
	var output bytes.Buffer
	forwarder := &lineForwarder{destination: &output}

	_, _ = forwarder.Write([]byte("first part"))
	_, _ = forwarder.Write([]byte(" completed\r\nsecond\rthird"))
	forwarder.Flush()

	if got, want := output.String(), "first part completed\nsecond\nthird\n"; got != want {
		t.Fatalf("forwarded output = %q, want %q", got, want)
	}
}

func TestWithCommandOutputUsesSharedWriter(t *testing.T) {
	var output bytes.Buffer
	ctx := WithCommandOutput(context.Background(), &output)
	writer := commandOutput(ctx)
	if writer == nil {
		t.Fatal("command output writer is missing")
	}
	_, _ = writer.Write([]byte("live output\n"))
	if got, want := output.String(), "live output\n"; got != want {
		t.Fatalf("live output = %q, want %q", got, want)
	}
}
