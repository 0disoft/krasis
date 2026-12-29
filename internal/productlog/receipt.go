package productlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
)

func saveDiagnosticReceipt(base, prefix, target string, value any) error {
	dir, err := productidentity.PrepareDiagnostics(base)
	if err != nil {
		return err
	}
	defer dir.Close()
	return writeDiagnosticReceipt(dir, prefix, target, value)
}

func writeDiagnosticReceipt(dir *securefs.Directory, prefix, target string, value any) error {
	f, temp, err := dir.CreateTemporary(prefix, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(temp)
	defer f.Close()
	if err = peercredentials.ProtectSecurityFileHandle(f); err != nil {
		return err
	}
	if err = json.NewEncoder(f).Encode(value); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return dir.Replace(temp, target)
}

func readDiagnosticReceipt[T any](dir *securefs.Directory, name string, limit int64, valid func(T) bool, invalid string) (*T, error) {
	f, err := dir.Open(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return decodeDiagnosticReceipt(f, limit, valid, invalid)
}

func decodeDiagnosticReceipt[T any](f *os.File, limit int64, valid func(T) bool, invalid string) (*T, error) {
	if err := peercredentials.ValidateSecurityFileHandle(f); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New(invalid)
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	var value T
	if d.Decode(&value) != nil || !valid(value) || d.Decode(new(any)) != io.EOF {
		return nil, errors.New(invalid)
	}
	return &value, nil
}
