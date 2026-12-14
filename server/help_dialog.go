package main

// A section's "(i) How ... works" explanation is a help dialog: helpTip is the trigger, which
// sits at the right of the section's title (or tab row) and takes no room of its own, and
// helpDialog is the native <dialog> it opens, with the same label as its title, the explanation
// and a close button. theme.js opens it with showModal() and closes it on Esc, the close button
// and a backdrop click, handing focus back to the trigger. Without JS the trigger is a plain link
// to the matching /about section, which has the full text.
//
// Both return template text, so a body may hold template actions. id is unique on the page
// (the dialog is help-<id>); label and about are fixed text.

// helpTip is the trigger that opens dialog help-<id>, or without JS goes to /about#<about>.
func helpTip(id, label, about string) string {
	return `<a class="info-tip" href="/about#` + about + `" data-help="help-` + id + `" aria-haspopup="dialog" aria-controls="help-` + id + `" aria-label="` + label + `" title="` + label + `" data-turbo-prefetch="false"></a>`
}

// helpDialog is the dialog help-<id> titled label, holding body (template text).
func helpDialog(id, label, body string) string {
	return `<dialog class="info-dialog" id="help-` + id + `" aria-labelledby="help-` + id + `-title"><div class="info-dialog-box"><div class="info-dialog-head"><h2 id="help-` + id + `-title">` + label + `</h2><button type="button" class="info-dialog-close" data-help-close aria-label="Close">×</button></div><div class="info-body">` + body + `</div></div></dialog>`
}
