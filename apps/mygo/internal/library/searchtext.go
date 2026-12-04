package library

import "trie/internal/web"

// unshown are the elements of a page that are not part of its text: scripts, styles, buttons, templates.
var unshown = paired("script", "style", "button", "template", "noscript")

// SearchText is html's text as a find for the reader's agents looks in it: its words and its code, without scripts,
// styles, buttons or markup; the pictures a kept page holds inline are left out unread.
func SearchText(html string) string {
	html = unshown.ReplaceAllString(shorten(html).html, " ")
	html = codeHeader.ReplaceAllString(html, " ")
	html = comment.ReplaceAllString(html, "")
	html = blockTag.ReplaceAllString(html, " ")
	html = anyTag.ReplaceAllString(html, "")
	return web.JSTrim(spaces.ReplaceAllString(web.Decode(html), " "))
}
