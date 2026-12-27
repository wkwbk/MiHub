package secrets

import (
	"maps"
)

// EncryptMapPaths returns a copy of m (cloning only modified branches) with each non-empty plaintext string
// at paths encrypted via EnsureEncrypted. Boolean changed reports whether any field was newly encrypted.
func (k *Keyring) EncryptMapPaths(m map[string]any, paths [][]string) (map[string]any, bool, error) {
	if k == nil || m == nil || len(paths) == 0 {
		return m, false, nil
	}
	out := maps.Clone(m)
	changed := false
	for _, path := range paths {
		if len(path) == 0 {
			continue
		}
		didChange, err := transformPathInPlace(out, path, func(cur string) (string, bool, error) {
			return k.EnsureEncrypted(cur)
		})
		if err != nil {
			return nil, false, err
		}
		if didChange {
			changed = true
		}
	}
	if !changed {
		return m, false, nil
	}
	return out, true, nil
}

// DecryptMapPaths returns a copy of m (cloning only modified branches) with any encrypted string at paths decrypted.
func (k *Keyring) DecryptMapPaths(m map[string]any, paths [][]string) (map[string]any, error) {
	if k == nil || m == nil || len(paths) == 0 {
		return m, nil
	}
	out := maps.Clone(m)
	changed := false
	for _, path := range paths {
		if len(path) == 0 {
			continue
		}
		didChange, err := transformPathInPlace(out, path, func(cur string) (string, bool, error) {
			if !IsEncrypted(cur) {
				return cur, false, nil
			}
			plain, decErr := k.DecryptString(cur)
			if decErr != nil {
				return "", false, decErr
			}
			return plain, true, nil
		})
		if err != nil {
			return nil, err
		}
		if didChange {
			changed = true
		}
	}
	if !changed {
		return m, nil
	}
	return out, nil
}

func transformPathInPlace(root map[string]any, path []string, fn func(string) (string, bool, error)) (bool, error) {
	if len(path) == 1 {
		key := path[0]
		raw, exists := root[key]
		if !exists {
			return false, nil
		}
		str, ok := raw.(string)
		if !ok || str == "" {
			return false, nil
		}
		next, changed, err := fn(str)
		if err != nil || !changed {
			return false, err
		}
		root[key] = next
		return true, nil
	}

	childRaw, exists := root[path[0]]
	if !exists {
		return false, nil
	}
	childMap, ok := childRaw.(map[string]any)
	if !ok || childMap == nil {
		return false, nil
	}
	childClone := maps.Clone(childMap)
	changed, err := transformPathInPlace(childClone, path[1:], fn)
	if err != nil || !changed {
		return false, err
	}
	root[path[0]] = childClone
	return true, nil
}
