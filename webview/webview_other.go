//go:build !darwin || ios

package webview

type native struct{}

func newNative(*View) (*native, error) { return nil, ErrUnsupported }

func (*native) load(string)        {}
func (*native) eval(string)        {}
func (*native) gesturesReal() bool { return false }
func (*native) setZoom(float32)    {}
func (*native) close()             {}

// Supported reports whether New can make a view here.
func Supported() bool { return false }
