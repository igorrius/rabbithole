package diffparse

// Follow finds a line of the old version in the new one. If the line itself was
// changed or deleted, same is false and the place is where it was. An empty path
// means that the file is gone.
func Follow(files []FileDiff, path string, line int) (newPath string, newLine int, same bool) {
	for _, f := range files {
		if f.OldPath != path {
			continue
		}
		if f.NewPath == "" {
			return "", 0, false
		}
		shift := 0
		for _, h := range f.Hunks {
			if line < h.OldStart {
				break
			}
			if line < h.OldStart+h.OldLines {
				next := h.NewStart
				for _, l := range h.Lines {
					if l.OldNo == line {
						if l.NewNo == 0 {
							return f.NewPath, max(1, next), false
						}
						return f.NewPath, l.NewNo, true
					}
					if l.NewNo > 0 {
						next = l.NewNo + 1
					}
				}
			}
			shift = h.NewStart + h.NewLines - h.OldStart - h.OldLines
		}
		return f.NewPath, line + shift, true
	}
	return path, line, true
}
