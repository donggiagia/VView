package screen

import (
	"encoding/binary"
	"strings"
)

// fromBGRX turns 32-bit pixels, blue first, into RGBA.
func fromBGRX(dst, src []byte) {
	n := min(len(dst), len(src)) &^ 3
	for i := 0; i < n; i += 4 {
		v := binary.LittleEndian.Uint32(src[i : i+4 : i+4])
		binary.LittleEndian.PutUint32(dst[i:i+4:i+4], v&0x0000ff00|v>>16&0xff|v&0xff<<16|0xff000000)
	}
}

// cursorNames has the names X cursors go by, for those that a page calls
// something else. Themes use both the old X names and those of the web.
var cursorNames = map[string]string{
	"left_ptr": "default", "arrow": "default", "top_left_arrow": "default",
	"xterm": "text", "ibeam": "text",
	"hand": "pointer", "hand1": "pointer", "hand2": "pointer", "pointing_hand": "pointer",
	"watch": "wait", "left_ptr_watch": "progress", "half-busy": "progress",
	"cross": "crosshair", "tcross": "crosshair", "cross_reverse": "crosshair",
	"fleur": "move", "size_all": "move", "dnd-move": "move",
	"sb_h_double_arrow": "ew-resize", "size_hor": "ew-resize", "left_side": "w-resize", "right_side": "e-resize",
	"sb_v_double_arrow": "ns-resize", "size_ver": "ns-resize", "top_side": "n-resize", "bottom_side": "s-resize",
	"top_left_corner": "nw-resize", "top_right_corner": "ne-resize",
	"bottom_left_corner": "sw-resize", "bottom_right_corner": "se-resize",
	"size_fdiag": "nwse-resize", "size_bdiag": "nesw-resize", "split_h": "col-resize", "split_v": "row-resize",
	"question_arrow": "help", "whats_this": "help", "crossed_circle": "not-allowed", "forbidden": "not-allowed",
	"openhand": "grab", "closedhand": "grabbing",
}

var webCursors = " default none context-menu help pointer progress wait cell crosshair text vertical-text alias copy move no-drop " +
	"not-allowed grab grabbing all-scroll col-resize row-resize n-resize e-resize s-resize w-resize ne-resize nw-resize " +
	"se-resize sw-resize ew-resize ns-resize nesw-resize nwse-resize zoom-in zoom-out "

// cssCursor is what a page calls an X cursor.
func cssCursor(name string) string {
	if c, ok := cursorNames[name]; ok {
		return c
	}
	if name != "" && strings.Contains(webCursors, " "+name+" ") {
		return name
	}
	return "default"
}
