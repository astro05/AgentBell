// SPDX-License-Identifier: MIT

package desktop

import (
	"encoding/base64"
	"strings"

	"github.com/astro05/AgentBell/internal/platform"
)

// The app ID of Windows PowerShell itself: Windows knows it on every machine, so a toast shown
// under it needs no registration.
const powerShellAppID = `{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe`

// toastGroup is the group of every toast of AgentBell. With the replacement key (the Agent and
// the place) as the tag, an Agent's new toast for a project takes the place of its last one.
const toastGroup = "agentbell"

// The toast, without its two texts: a title and a body, and no sound of Windows' own (the Sound
// is AgentBell's part).
const toastXML = `<toast><visual><binding template="ToastGeneric"><text/><text/></binding></visual><audio silent="true"/></toast>`

// toastXMLFor is toastXML, clickable when session is a Session key: a click opens the agentbell:
// URL of the Session, which Windows hands to the program registered for it (D25). The key is
// 16 hex characters, nothing else: it is safe in the XML and in the script's quotes.
func toastXMLFor(session string) string { return toastXMLWith(session, "protocol") }

// toastXMLWith is toastXMLFor with the toast's activation type: "protocol", or "foreground",
// which hands the same URL to the COM activator of D26 instead.
func toastXMLWith(session, activation string) string {
	if !isSessionKey(session) {
		return toastXML
	}
	return strings.Replace(toastXML, "<toast>", `<toast launch="`+LaunchURL(session)+`" activationType="`+activation+`">`, 1)
}

// withoutSession is n, not clickable.
func withoutSession(n Notification) Notification {
	n.Session = ""
	return n
}

// toastScript returns the Windows PowerShell script that shows n as a toast. The script is the
// same for every Notification but for three values, which it holds as base64 and decodes itself:
// no text of an Agent is ever part of the script's source (INV-06). Windows takes a tag of at
// most 64 characters; a longer key gets a toast without one, which then replaces nothing.
func toastScript(n Notification) string {
	b64 := func(s string) string { return "'" + base64.StdEncoding.EncodeToString([]byte(s)) + "'" }
	return `$ErrorActionPreference = 'Stop'
function Text($b64) { [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($b64)) }
$title = Text ` + b64(n.Title) + `
$body = Text ` + b64(n.Body) + `
$tag = Text ` + b64(n.Key) + `
[void][Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime]
[void][Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime]
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml('` + toastXMLFor(n.Session) + `')
$texts = $xml.GetElementsByTagName('text')
[void]$texts.Item(0).AppendChild($xml.CreateTextNode($title))
[void]$texts.Item(1).AppendChild($xml.CreateTextNode($body))
$toast = New-Object Windows.UI.Notifications.ToastNotification $xml
if ($tag -and $tag.Length -le 64) { $toast.Tag = $tag }
$toast.Group = '` + toastGroup + `'
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('` + powerShellAppID + `').Show($toast)
`
}

// powerShellArgs are the arguments, after its path, with which Windows PowerShell shows n.
func powerShellArgs(n Notification) []string {
	return []string{"-NoProfile", "-NonInteractive", "-EncodedCommand", platform.PowerShellEncoded(toastScript(n))}
}
