package productlog

import "encoding/hex"

func validHex(value string, size int) bool {
	if len(value) != size {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// Connection updates diagnostic context only; it never grants peer authority.
func (logger *Logger) Connection(id string) {
	if logger == nil {
		return
	}
	if !validHex(id, 64) {
		id = ""
	}
	logger.connection.Store(&id)
}

// ConnectionSnapshot freezes the validated TLS diagnostic digest before
// asynchronous failure logging can race a reconnect.
func (logger *Logger) ConnectionSnapshot() string {
	if logger != nil {
		if id := logger.connection.Load(); id != nil {
			return *id
		}
	}
	return ""
}
