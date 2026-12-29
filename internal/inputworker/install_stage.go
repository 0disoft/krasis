package inputworker

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
)

// The caller holds the verified installation pins until both copies finish.
func backupImageReader(file *os.File) (io.Reader, error) {
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 60<<20 {
		return nil, ErrAuthority
	}
	return io.NewSectionReader(file, 0, info.Size()), nil
}

// Only the two fixed images in a private staging directory are independent.
// Join both even on failure before releasing pins or beginning rollback.
func writeInstallSet(ctx context.Context, agent, input io.Reader, record []byte, write func(int, io.Reader) error) error {
	if ctx.Err() != nil {
		return ErrAuthority
	}
	done := make(chan error, 1)
	go func() { done <- write(0, agent) }()
	inputErr := write(1, input)
	if err := <-done; err != nil {
		return err
	}
	if inputErr != nil {
		return inputErr
	}
	if ctx.Err() != nil {
		return ErrAuthority
	}
	return write(2, bytes.NewReader(record))
}

// The installer uses FILE_FLAG_WRITE_THROUGH. Batch executable writes while
// keeping small journal writes direct and cancellation checks every 64 KiB.
func copyInstallData(ctx context.Context, dst io.Writer, src io.Reader) error {
	reader := &contextInstallReader{ctx: ctx, reader: src}
	if data, ok := src.(*bytes.Reader); ok && data.Len() <= 64<<10 {
		_, err := io.Copy(dst, reader)
		return err
	}
	out := bufio.NewWriterSize(dst, 1<<20)
	// Hide ReadFrom so bufio cannot delegate small writes to the file.
	if _, err := io.Copy(struct{ io.Writer }{out}, reader); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ErrAuthority
	}
	return out.Flush()
}

type contextInstallReader struct {
	ctx    context.Context
	reader io.Reader
}

func (reader *contextInstallReader) Read(data []byte) (int, error) {
	if reader.ctx.Err() != nil {
		return 0, ErrAuthority
	}
	if len(data) > 64<<10 {
		data = data[:64<<10]
	}
	return reader.reader.Read(data)
}

// Only run independent operations on distinct installation directories.
// Both must release their pins before any rename, cleanup or rollback.
func joinInstallDirectories(ctx context.Context, first, second func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- first() }()
	err := second()
	if firstErr := <-done; firstErr != nil {
		return firstErr
	}
	if err != nil {
		return err
	}
	return ctx.Err()
}

func verifyInstallReplacement(ctx context.Context, hasTarget, hasActive bool, candidate, active func() error) error {
	switch {
	case hasTarget && hasActive:
		return joinInstallDirectories(ctx, candidate, active)
	case hasTarget:
		return candidate()
	case hasActive:
		return active()
	default:
		return ctx.Err()
	}
}
