package sdk

// overrideQueryParam replaces all occurrences of key in pairs with val, or appends
// the pair if key is absent. It keeps relative ordering stable for signing.
func overrideQueryParam(pairs [][2]string, key, val string) [][2]string {
	found := false
	out := make([][2]string, 0, len(pairs)+1)
	for _, kv := range pairs {
		if kv[0] == key {
			if !found {
				out = append(out, [2]string{key, val})
				found = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !found {
		out = append(out, [2]string{key, val})
	}
	return out
}
