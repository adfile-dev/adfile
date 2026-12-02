package adfile

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// Asset is a file that ads are made with or shown beside: an image. A
// platform has it uploaded once, and the objects that use it name it.
type Asset struct {
	// File is the file's path, relative to the configuration file.
	File string

	// URL is an optional address the same content is served at, for
	// whoever is on the internet: some platforms fetch an image, and take
	// none that is sent to them.
	URL string
}

// AssetRef returns how an asset is named where a configuration is expanded
// for a platform, and where an account is read against it: the asset's
// name and what identifies its content, a digest of it. Another file under
// the same name is another asset to a platform, which keeps what it has
// been given as it was.
func AssetRef(name string, content []byte) string {
	sum := sha256.Sum256(content)
	return name + "@" + hex.EncodeToString(sum[:6])
}

// assetPrefix sets the paths of assets apart from those of objects in a
// platform's part of the lock.
const assetPrefix = "@asset/"

// AssetPath is where the lock keeps the id an asset has on a platform, by
// the asset's reference.
func AssetPath(ref string) string {
	return assetPrefix + ref
}

// AssetCopyPath is where the lock keeps the id of another copy of an asset
// that a platform has: the same content, given to it more than once by a
// person, is one asset of the configuration and several of the platform.
// The copies are numbered from 2.
func AssetCopyPath(ref string, n int) string {
	return fmt.Sprintf(
		"%s%s#%d",
		assetPrefix, ref, n,
	)
}

// KeepAsset has a platform's part of the lock keep an id the platform has
// an asset by: as the asset's, or as a copy's where the asset has an id
// already. It reports whether the lock did not have the id.
func KeepAsset(ids map[string]string, ref, id string) bool {
	path := AssetPath(ref)
	for n := 2; ; n++ {
		had, taken := ids[path]
		switch {
		case !taken:
			ids[path] = id
			return true
		case had == id:
			return false
		}
		path = AssetCopyPath(ref, n)
	}
}

// AssetIDs returns, of a platform's part of the lock, the reference of each
// asset the platform has, by the asset's id there. Every copy of an asset
// is of the asset's reference.
func AssetIDs(ids map[string]string) map[string]string {
	refs := make(map[string]string)
	for path, id := range ids {
		ref, ok := strings.CutPrefix(path, assetPrefix)
		if !ok {
			continue
		}
		// A reference ends with a digest, which has no number sign; a
		// name may.
		if at := strings.LastIndexByte(ref, '@'); at >= 0 {
			if n := strings.IndexByte(ref[at:], '#'); n >= 0 {
				ref = ref[:at+n]
			}
		}
		refs[id] = ref
	}
	return refs
}

// MapAssets returns a value with every asset it names, as its schema says
// where, named as fn has it. The value itself is left as it is.
func MapAssets(s *Schema, v any, fn func(name string) string) any {
	if s = s.Of(v); s == nil {
		return v
	}
	switch s.Type {
	case TypeAsset:
		if name, ok := v.(string); ok {
			return fn(name)
		}
	case TypeList:
		list, _ := v.([]any)
		if list == nil {
			return v
		}
		ret := make([]any, len(list))
		for i, e := range list {
			ret[i] = MapAssets(s.Elem, e, fn)
		}
		return ret
	case TypeObject:
		obj, _ := v.(map[string]any)
		if obj == nil {
			return v
		}
		ret := make(map[string]any, len(obj))
		for name, fv := range obj {
			ret[name] = fv
			if f := s.field(name); f != nil {
				ret[name] = MapAssets(&f.Schema, fv, fn)
			}
		}
		return ret
	}
	return v
}

// MapAssets names every asset the tree's objects name on a platform as fn
// has it: what a platform read by its ids, by the names the configuration
// has given them.
func (t *Tree) MapAssets(platform string, s PlatformSchema, fn func(name string) string) {
	block := func(s *Schema, platforms map[string]Block) {
		if b, has := platforms[platform]; has {
			platforms[platform], _ = MapAssets(s, b, fn).(map[string]any)
		}
	}
	for i := range t.Campaigns {
		c := &t.Campaigns[i]
		block(&s.Campaign, c.Campaign.Platforms)
		for j := range c.Groups {
			g := &c.Groups[j]
			block(&s.Group, g.Group.Platforms)
			for k := range g.Ads {
				block(&s.Ad, g.Ads[k].Ad.Platforms)
			}
		}
	}
}
