package adfile

import "maps"

// Unmanaged is the value of a field that is left to the platform: the
// configuration writes the field and says of it only that it is the
// platform's. It is never compared with what the platform has, never
// sent to it and never in a change, so the platform keeps what it has
// of the field, and gives one that is made what it gives one that was
// told nothing. A field that is written so is written: one that is
// required and left to the platform is there.
//
// It is the value of a field of a block, or of an object in one, and
// of nothing in a list.
type Unmanaged struct{}

// UnmanagedTag is how a configuration writes [Unmanaged], and a plan
// with it: a tag in place of the field's value.
const UnmanagedTag = "!platform"

// isUnmanaged reports whether a value is a field left to the platform.
func isUnmanaged(v any) bool {
	_, is := v.(Unmanaged)
	return is
}

// hasUnmanaged reports whether a value is left to the platform, or has
// such a field anywhere in it.
func hasUnmanaged(v any) bool {
	switch v := v.(type) {
	case Unmanaged:
		return true
	case map[string]any:
		for _, fv := range v {
			if hasUnmanaged(fv) {
				return true
			}
		}
	case []any:
		for _, e := range v {
			if hasUnmanaged(e) {
				return true
			}
		}
	}
	return false
}

// managed returns a block without the fields that are left to the
// platform, those of the objects in it too: what a platform is given of
// it. A block that has none is returned as it is.
func managed(block Block) Block {
	if !hasUnmanaged(block) {
		return block
	}
	ret := maps.Clone(block)
	for name, v := range ret {
		switch v := v.(type) {
		case Unmanaged:
			delete(ret, name)
		case map[string]any:
			ret[name] = managed(v)
		}
	}
	return ret
}
