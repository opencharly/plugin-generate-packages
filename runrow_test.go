package generatepackages

import (
	"context"
	"encoding/json"
	"io"
	"testing"

	pb "github.com/opencharly/spec/proto"
	"google.golang.org/grpc"
)

// fakeRunStream answers one #RunInput frame and records the frames the server sends.
type fakeRunStream struct {
	grpc.ServerStream
	frames []*pb.TerminalFrame
	sent   []*pb.TerminalFrame
}

func (f *fakeRunStream) Recv() (*pb.TerminalFrame, error) {
	if len(f.frames) == 0 {
		return nil, io.EOF
	}
	fr := f.frames[0]
	f.frames = f.frames[1:]
	return fr, nil
}

func (f *fakeRunStream) Send(fr *pb.TerminalFrame) error {
	f.sent = append(f.sent, fr)
	return nil
}

func (f *fakeRunStream) Context() context.Context { return context.Background() }

// TestRunRowServesTheArgsAndExitStatus drives the `run` row with #RunInput{config:{args}}
// and asserts the error path streams the CLI error and the exit status frame.
func TestRunRowServesTheArgsAndExitStatus(t *testing.T) {
	input, _ := json.Marshal(map[string]any{"config": map[string]any{"args": []string{"--this-flag-does-not-exist"}}})
	stream := &fakeRunStream{frames: []*pb.TerminalFrame{{InputJson: input}}}
	if err := (server{NewMeta()}).Run(stream); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(stream.sent) == 0 {
		t.Fatal("Run sent no frames")
	}
	var sawStderr bool
	for _, fr := range stream.sent {
		var arm struct {
			Chunk *struct {
				Stream string `json:"stream"`
				Data   string `json:"data"`
			} `json:"chunk"`
		}
		if json.Unmarshal(fr.GetStreamJson(), &arm) == nil && arm.Chunk != nil && arm.Chunk.Stream == "stderr" && arm.Chunk.Data != "" {
			sawStderr = true
		}
	}
	if !sawStderr {
		t.Fatalf("Run sent no stderr chunk for the invalid flag: %+v", stream.sent)
	}
	var exit struct {
		Exit *struct {
			ExitStatus int `json:"exit_status"`
		} `json:"exit"`
	}
	if err := json.Unmarshal(stream.sent[len(stream.sent)-1].GetStreamJson(), &exit); err != nil || exit.Exit == nil || exit.Exit.ExitStatus != 1 {
		t.Fatalf("last frame = %s, want exit_status 1", stream.sent[len(stream.sent)-1].GetStreamJson())
	}
}
