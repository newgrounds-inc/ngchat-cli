# The README's hero GIF: the splash, the demo room coming alive, a
# mention completed and answered with an emoji, and the key card.
# Recorded by record.sh, which fills in @THEME@; see docs/media.md.

Output docs/media/demo.gif

Set Shell bash
Set FontSize 16
Set Width 1040
Set Height 600
Set Padding 14
Set Framerate 20
Set TypingSpeed 75ms
Set Theme @THEME@

Env PATH "/opt/bin:/usr/local/bin:/usr/bin:/bin"
Env TERM "xterm-256color"
Env COLORTERM "truecolor"

Hide
Type "clear; demo -ngchat /opt/bin/ngchat"
Enter
Show

# The splash, then the timeline up to yurgenburgen's mention.
Sleep 10s

Type "@yur"
Sleep 900ms
Tab
Type "deal, I'll take the music :fire"
Sleep 1.2s
Enter
Sleep 400ms
Enter
Sleep 2s

Type "/"
Sleep 1.5s
Type "ke"
Sleep 700ms
Enter
Sleep 300ms
Enter
Sleep 4s

Hide
Ctrl+C
Sleep 500ms
