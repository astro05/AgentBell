// SPDX-License-Identifier: MIT

package desktop

import (
	"encoding/base64"
	"encoding/binary"
	"unicode/utf16"
)

// The app ID of Windows PowerShell itself: Windows knows it on every machine, so a toast shown
// under it needs no registration.
const powerShellAppID = `{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe`

// toastGroup is the group of every toast of AgentBell. With the Agent's ID as the tag, an
// Agent's new toast takes the place of its last one.
const toastGroup = "agentbell"

// The toast, without its two texts: a title and a body, and no sound of Windows' own (the Sound
// is AgentBell's part).
const toastXML = `<toast><visual><binding template="ToastGeneric"><text/><text/></binding></visual><audio silent="true"/></toast>`

// toastScript returns the Windows PowerShell script that shows n as a toast. The script is the
// same for every Notification but for three values, which it holds as base64 and decodes itself:
// no text of an Agent is ever part of the script's source (INV-06). Windows takes a tag of at
// most 64 characters; a longer Agent ID gets a toast without one, which then replaces nothing.
func toastScript(n Notification) string {
	b64 := func(s string) string { return "'" + base64.StdEncoding.EncodeToString([]byte(s)) + "'" }
	return `$ErrorActionPreference = 'Stop'
function Text($b64) { [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($b64)) }
$title = Text ` + b64(n.Title) + `
$body = Text ` + b64(n.Body) + `
$tag = Text ` + b64(n.AgentID) + `
[void][Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime]
[void][Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime]
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml('` + toastXML + `')
$texts = $xml.GetElementsByTagName('text')
[void]$texts.Item(0).AppendChild($xml.CreateTextNode($title))
[void]$texts.Item(1).AppendChild($xml.CreateTextNode($body))
$toast = New-Object Windows.UI.Notifications.ToastNotification $xml
if ($tag -and $tag.Length -le 64) { $toast.Tag = $tag }
$toast.Group = '` + toastGroup + `'
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('` + powerShellAppID + `').Show($toast)
`
}

// encodedCommand returns script as the value of PowerShell's -EncodedCommand: base64 of UTF-16,
// low byte first. The script then needs no quoting on any command line.
func encodedCommand(script string) string {
	units := utf16.Encode([]rune(script))
	b := make([]byte, 0, 2*len(units))
	for _, u := range units {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return base64.StdEncoding.EncodeToString(b)
}
