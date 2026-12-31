package tui

// listCursor is the highlighted item and scroll offset of a modal list.
type listCursor struct {
	index  int
	offset int
}

// handleKey moves the cursor. Letters are not handled, because most lists sit
// below a text field.
func (c *listCursor) handleKey(key string, count, visible int) bool {
	switch key {
	case "up":
		c.index--
	case "down":
		c.index++
	case "pgup":
		c.index -= visible
	case "pgdown":
		c.index += visible
	default:
		return false
	}
	c.index = max(0, min(c.index, count-1))
	c.offset = max(0, min(c.offset, c.index), c.index-visible+1)
	return true
}

// window returns the range of items to draw.
func (c listCursor) window(count, visible int) (start, end int) {
	start = max(0, min(c.offset, count-visible))
	return start, min(count, start+visible)
}

// modalRows returns how many list rows fit in a modal that has the given
// number of other lines, or fallback while the height is unknown.
func (m Model) modalRows(otherLines, fallback int) int {
	if m.height <= 0 {
		return fallback
	}
	// Application padding, borders and up to three lines of key hints; roomy
	// modals add a logo, inner padding and spacing.
	chrome := appPaddingY + 2 + 4
	if !m.compact() {
		chrome += 8
	}
	return max(3, m.height-chrome-otherLines)
}
