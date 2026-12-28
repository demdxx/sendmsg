package attach

import (
	"io"
	"sync"
)

// IO is an attach with content from the reader.
// The reader is read once on the first access to the content.
type IO struct {
	name        string
	contentType string
	reader      io.Reader

	once    sync.Once
	content []byte
	err     error
}

// NewIO creates a new io attach
func NewIO(name, contentType string, content io.Reader) *IO {
	return &IO{
		name:        name,
		contentType: contentType,
		reader:      content,
	}
}

// Name returns the name of the attach
func (a *IO) Name() string { return a.name }

// ContentType returns the content type of the attach
func (a *IO) ContentType() string { return a.contentType }

// Content returns the content of the attach. Check Err for a reading error.
func (a *IO) Content() []byte {
	a.read()
	return a.content
}

// Err returns the error of reading the content
func (a *IO) Err() error {
	a.read()
	return a.err
}

func (a *IO) read() {
	a.once.Do(func() {
		if a.reader != nil {
			a.content, a.err = io.ReadAll(a.reader)
		}
	})
}

// Close closes the content reader
func (a *IO) Close() error {
	if closer, ok := a.reader.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}
