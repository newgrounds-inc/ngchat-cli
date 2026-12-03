# One theme's screenshot: the demo room joined, the mention in, and
# the @ list open. record.sh fills in @NAME@ and @THEME@.

Output "/tmp/theme.gif"

Set Shell bash
Set FontSize 16
Set Width 1040
Set Height 600
Set Padding 14
Set Theme @THEME@

Env PATH "/opt/bin:/usr/local/bin:/usr/bin:/bin"
Env TERM "xterm-256color"
Env COLORTERM "truecolor"
Env NGCHAT_THEME "@NAME@"
Env NGCHAT_NO_SPLASH "1"

Hide
Type "clear; demo -ngchat /opt/bin/ngchat"
Enter
Sleep 9.5s
Type "@"
Sleep 600ms
Show
Sleep 200ms
Screenshot "docs/media/themes/@NAME@.png"
Hide
Ctrl+C
Sleep 300ms
