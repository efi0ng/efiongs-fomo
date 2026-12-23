package mapcaretaker

// Next is the first card of queue (the audit order, file names) that is not protected and not in skip.
func Next(queue []string, s Settings, skip []string) (string, bool) {
	for _, name := range queue {
		if !s.IsProtected(name) && !contains(skip, name) {
			return name, true
		}
	}
	return "", false
}
