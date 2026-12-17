package dao

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

type Engine interface {
	Run(context.Context, string, string, ...string) ([]byte, string, error)
}
type localEngine struct{}

func NewEngine() Engine { return localEngine{} }

// boundedBuffer drains output while bounding diagnostic memory.
type boundedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if b.Len() < b.limit {
		keep := min(n, b.limit-b.Len())
		_, _ = b.Buffer.Write(p[:keep])
	}
	return n, nil
}
func (localEngine) Run(ctx context.Context, dir, program string, args ...string) ([]byte, string, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	var stdout boundedBuffer
	stdout.limit = 24 << 20
	var stderr boundedBuffer
	stderr.limit = 64 << 10
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, stderr.String(), ctx.Err()
	}
	if err != nil {
		return nil, stderr.String(), fmt.Errorf("%s 执行失败：%w；%s", program, err, strings.TrimSpace(stderr.String()))
	}
	if stdout.Len() == stdout.limit {
		return nil, stderr.String(), fmt.Errorf("转换中间结果超过限制")
	}
	return stdout.Bytes(), stderr.String(), nil
}
