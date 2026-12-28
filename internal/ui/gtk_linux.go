package ui

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The GTK and WebKitGTK functions in use. The libraries are opened when the
// first window is needed, so that this program is built without a C compiler
// and its core runs without them.
var gtk struct {
	initCheck             func(argc, argv uintptr) int32
	main                  func()
	mainQuit              func()
	eventsPending         func() int32
	mainIteration         func() int32
	windowNew             func(kind int32) uintptr
	windowSetTitle        func(w uintptr, s string)
	windowSetIconName     func(s string)
	windowSetDefaultSize  func(w uintptr, x, y int32)
	windowSetResizable    func(w uintptr, on int32)
	windowSetPosition     func(w uintptr, p int32)
	windowSetGravity      func(w uintptr, g int32)
	windowSetTypeHint     func(w uintptr, h int32)
	windowSetSkipTaskbar  func(w uintptr, on int32)
	windowSetSkipPager    func(w uintptr, on int32)
	windowSetKeepAbove    func(w uintptr, on int32)
	windowSetFocusOnMap   func(w uintptr, on int32)
	windowSetDecorated    func(w uintptr, on int32)
	windowMove            func(w uintptr, x, y int32)
	windowResize          func(w uintptr, x, y int32)
	windowGetPosition     func(w uintptr, x, y *int32)
	windowGetSize         func(w uintptr, x, y *int32)
	windowFullscreen      func(w uintptr)
	windowUnfullscreen    func(w uintptr)
	windowMaximize        func(w uintptr)
	windowUnmaximize      func(w uintptr)
	windowIconify         func(w uintptr)
	windowDeiconify       func(w uintptr)
	windowPresentWithTime func(w uintptr, t uint32)
	containerAdd          func(c, w uintptr)
	widgetShowAll         func(w uintptr)
	widgetDestroy         func(w uintptr)
	widgetSetSizeRequest  func(w uintptr, x, y int32)
	widgetGetWindow       func(w uintptr) uintptr
	widgetGrabFocus       func(w uintptr)

	messageDialogNew       func(parent uintptr, flags, kind, buttons int32, format uintptr) uintptr
	messageDialogSetMarkup func(d uintptr, s string)
	dialogAddButton        func(d uintptr, s string, id int32) uintptr
	dialogSetDefault       func(d uintptr, id int32)
	dialogGetContentArea   func(d uintptr) uintptr
	dialogRun              func(d uintptr) int32
	checkButtonNew         func(s string) uintptr
	toggleGetActive        func(b uintptr) int32
	chooserNativeNew       func(title string, parent uintptr, action int32, accept, cancel uintptr) uintptr
	nativeDialogRun        func(d uintptr) int32
	chooserSetOverwrite    func(c uintptr, on int32)
	chooserSetFolder       func(c uintptr, s string) int32
	chooserSetName         func(c uintptr, s string)
	chooserGetFilename     func(c uintptr) string

	setAllowedBackends func(s string)
	displayGetDefault  func() uintptr
	displayGetPrimary  func(d uintptr) uintptr
	displayGetMonitor  func(d uintptr, i int32) uintptr
	displayMonitorAt   func(d, w uintptr) uintptr
	monitorGetWorkarea func(m uintptr, r *area)
	gdkWindowRaise     func(w uintptr)
	x11GetServerTime   func(w uintptr) uint32
	setProgramName     func(s string)
	idleAdd            func(f, data uintptr) uint32
	signalConnect      func(o uintptr, name string, f, data, free uintptr, flags int32) uint64
	objectUnref        func(o uintptr)
	newWebView         func(kind uintptr, a string, ephemeral int32, b string, ctx uintptr, c string, policies uintptr, end uintptr) uintptr // g_object_new
	sigaction          func(sig int32, set, get unsafe.Pointer) int32
	webContextNew      func() uintptr
	webContextGetData  func(c uintptr) uintptr
	webDataSetProxy    func(d uintptr, mode int32, settings uintptr)
	webViewType        func() uintptr
	webPolicies        func(name string, value int32, end uintptr) uintptr
	webViewLoad        func(v uintptr, url string)
	webViewGetSettings func(v uintptr) uintptr
	webSettingsGesture func(s uintptr, on int32)
	webSettingsConsole func(s uintptr, on int32)
}

type area struct{ X, Y, W, H int32 }

const webkitLib = "libwebkit2gtk-4.1.so.0"

func load(lib string, funcs map[string]any) error {
	h, err := purego.Dlopen(lib, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	for name, p := range funcs {
		a, err := purego.Dlsym(h, name)
		if err != nil {
			return err
		}
		purego.RegisterFunc(p, a)
	}
	return nil
}

// openGTK must be called on the main thread before anything else here.
var openGTK = sync.OnceValue(func() error {
	g := &gtk
	for _, l := range []struct {
		lib   string
		funcs map[string]any
	}{
		{"libc.so.6", map[string]any{"sigaction": &g.sigaction}},
		{"libglib-2.0.so.0", map[string]any{"g_set_prgname": &g.setProgramName, "g_idle_add": &g.idleAdd}},
		{"libgobject-2.0.so.0", map[string]any{"g_signal_connect_data": &g.signalConnect, "g_object_unref": &g.objectUnref, "g_object_new": &g.newWebView}},
		{"libgdk-3.so.0", map[string]any{
			"gdk_set_allowed_backends": &g.setAllowedBackends, "gdk_display_get_default": &g.displayGetDefault,
			"gdk_display_get_primary_monitor": &g.displayGetPrimary, "gdk_display_get_monitor": &g.displayGetMonitor,
			"gdk_display_get_monitor_at_window": &g.displayMonitorAt, "gdk_monitor_get_workarea": &g.monitorGetWorkarea,
			"gdk_window_raise": &g.gdkWindowRaise, "gdk_x11_get_server_time": &g.x11GetServerTime,
		}},
		{"libgtk-3.so.0", map[string]any{
			"gtk_init_check": &g.initCheck, "gtk_main": &g.main, "gtk_main_quit": &g.mainQuit,
			"gtk_events_pending": &g.eventsPending, "gtk_main_iteration": &g.mainIteration,
			"gtk_window_new": &g.windowNew, "gtk_window_set_title": &g.windowSetTitle, "gtk_window_set_default_icon_name": &g.windowSetIconName,
			"gtk_window_set_default_size": &g.windowSetDefaultSize, "gtk_window_set_resizable": &g.windowSetResizable,
			"gtk_window_set_position": &g.windowSetPosition, "gtk_window_set_gravity": &g.windowSetGravity,
			"gtk_window_set_type_hint": &g.windowSetTypeHint, "gtk_window_set_skip_taskbar_hint": &g.windowSetSkipTaskbar,
			"gtk_window_set_skip_pager_hint": &g.windowSetSkipPager, "gtk_window_set_keep_above": &g.windowSetKeepAbove,
			"gtk_window_set_focus_on_map": &g.windowSetFocusOnMap, "gtk_window_set_decorated": &g.windowSetDecorated,
			"gtk_window_move": &g.windowMove, "gtk_window_resize": &g.windowResize,
			"gtk_window_get_position": &g.windowGetPosition, "gtk_window_get_size": &g.windowGetSize,
			"gtk_window_fullscreen": &g.windowFullscreen, "gtk_window_unfullscreen": &g.windowUnfullscreen,
			"gtk_window_maximize": &g.windowMaximize, "gtk_window_unmaximize": &g.windowUnmaximize,
			"gtk_window_iconify": &g.windowIconify, "gtk_window_deiconify": &g.windowDeiconify,
			"gtk_window_present_with_time": &g.windowPresentWithTime, "gtk_container_add": &g.containerAdd,
			"gtk_widget_show_all": &g.widgetShowAll, "gtk_widget_destroy": &g.widgetDestroy,
			"gtk_widget_set_size_request": &g.widgetSetSizeRequest, "gtk_widget_get_window": &g.widgetGetWindow,
			"gtk_widget_grab_focus":  &g.widgetGrabFocus,
			"gtk_message_dialog_new": &g.messageDialogNew, "gtk_message_dialog_set_markup": &g.messageDialogSetMarkup,
			"gtk_dialog_add_button": &g.dialogAddButton, "gtk_dialog_set_default_response": &g.dialogSetDefault,
			"gtk_dialog_get_content_area": &g.dialogGetContentArea, "gtk_dialog_run": &g.dialogRun,
			"gtk_check_button_new_with_label": &g.checkButtonNew, "gtk_toggle_button_get_active": &g.toggleGetActive,
			"gtk_file_chooser_native_new": &g.chooserNativeNew, "gtk_native_dialog_run": &g.nativeDialogRun,
			"gtk_file_chooser_set_do_overwrite_confirmation": &g.chooserSetOverwrite,
			"gtk_file_chooser_set_current_folder":            &g.chooserSetFolder,
			"gtk_file_chooser_set_current_name":              &g.chooserSetName,
			"gtk_file_chooser_get_filename":                  &g.chooserGetFilename,
		}},
	} {
		if err := load(l.lib, l.funcs); err != nil {
			return err
		}
	}
	g.setAllowedBackends("x11") // Wayland lets no window choose its place
	g.setProgramName("vview")   // which the desktop entry goes by
	if g.initCheck(0, 0) == 0 {
		return errors.New("GTK finds no display")
	}
	g.windowSetIconName("vview")
	fixSignals()
	return nil
})

var openWebKit = sync.OnceValue(func() error {
	g := &gtk
	return load(webkitLib, map[string]any{
		"webkit_web_context_new_ephemeral":                            &g.webContextNew,
		"webkit_web_context_get_website_data_manager":                 &g.webContextGetData,
		"webkit_website_data_manager_set_network_proxy_settings":      &g.webDataSetProxy,
		"webkit_web_view_get_type":                                    &g.webViewType,
		"webkit_website_policies_new_with_policies":                   &g.webPolicies,
		"webkit_web_view_load_uri":                                    &g.webViewLoad,
		"webkit_web_view_get_settings":                                &g.webViewGetSettings,
		"webkit_settings_set_media_playback_requires_user_gesture":    &g.webSettingsGesture,
		"webkit_settings_set_enable_write_console_messages_to_stdout": &g.webSettingsConsole,
	})
})

// fixSignals has the signal handlers of the libraries run on the stack that
// Go sets aside for them. Without this Go ends the program when, say, a child
// process of WebKit exits. Handlers appear as the libraries come into use.
func fixSignals() {
	const onStack, flagsAt = 0x08000000, 136
	for sig := int32(1); sig < 32; sig++ {
		var act [152]byte // struct sigaction of glibc on 64-bit PCs
		if gtk.sigaction(sig, nil, unsafe.Pointer(&act)) != 0 {
			continue
		}
		handler := *(*uintptr)(unsafe.Pointer(&act))
		flags := (*uint32)(unsafe.Pointer(&act[flagsAt]))
		if handler > 1 && *flags&onStack == 0 {
			*flags |= onStack
			gtk.sigaction(sig, unsafe.Pointer(&act), nil)
		}
	}
}

// Calls for the main thread, by number.
var (
	queue  sync.Map
	queued atomic.Uintptr
	onIdle = sync.OnceValue(func() uintptr {
		return purego.NewCallback(func(n uintptr) uintptr {
			if f, ok := queue.LoadAndDelete(n); ok {
				f.(func())()
			}
			return 0 // once only
		})
	})
)

// dispatch has the main thread call f, soon.
func dispatch(f func()) {
	n := queued.Add(1)
	queue.Store(n, f)
	gtk.idleAdd(onIdle(), n)
}

// flush lets GTK do what is waiting, such as taking a closed dialog off the
// screen.
func flush() {
	for i := 0; i < 100 && gtk.eventsPending() != 0; i++ {
		gtk.mainIteration()
	}
}

// Self is for a check of the installation: it opens the libraries.
func Self() error {
	if err := openGTK(); err != nil {
		return err
	}
	if err := openWebKit(); err != nil {
		return fmt.Errorf("%w (%v)", ErrNoWebView, err)
	}
	return nil
}

// HasWebView reports whether windows can be shown at all. It does not load
// anything, as the core asks as well.
func HasWebView() bool {
	dirs := []string{"/usr/lib/x86_64-linux-gnu/", "/usr/lib64/", "/usr/lib/"}
	for _, d := range dirs {
		if _, err := os.Stat(d + webkitLib); err == nil {
			return true
		}
	}
	return false
}
