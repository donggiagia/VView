// Package about holds the product name, version and copyright notice.
package about

const (
	Name      = "VView"
	Version   = "0.3.2"
	Copyright = "(C)Copyright 2027 by David Le. Phone/Zalo/Whatsapp: +84909727011 - E-mail: donggiagia68@gmail.com"
)

// Sites are the websites the About dialog leads to. The window only names one
// by its place here, so that no page can have another address opened.
var Sites = [...]string{"www.donggiagia.com", "www.vietit.com.vn"}

// DefaultServer is the rendezvous server a new installation uses. It can be
// set at build time with -ldflags "-X vview/internal/about.DefaultServer=…".
var DefaultServer = ""
