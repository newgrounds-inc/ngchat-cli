# Themes

ngchat ships ten themes, five for dark terminals and five for light
ones. With nothing set it uses `ngchat`, and switches to
`ngchat-light` when the terminal reports a light background. To pick
one yourself:

```sh
NGCHAT_THEME=fathom ngchat
```

A named theme is used whatever the background, and the terminal keeps
its own background either way, so pick one of the right kind. On a
16-color terminal every theme gives way to a hand-picked 16-color
palette for dark or light backgrounds, and `NO_COLOR` drops color
altogether.

Every screenshot below is the same made-up demo room (`cmd/demo`) in
a terminal about 100 columns wide, set to the theme's own background
color; how they are made is in [media.md](media.md).

## Dark terminals

### `ngchat`

The site's own NG Chat theme: orange status bar, soft gold names, copper
mods, your own name in blue. The default on a dark terminal.

![The demo room in the ngchat theme](media/themes/ngchat.png)

### `classic`

The legacy chat's gold on near-black, where every name was NG gold.

![The demo room in the classic theme](media/themes/classic.png)

### `neon`

Cyberpunk: periwinkle-violet names, electric-cyan mods and links,
acid-lime self, hot-magenta DMs, an ultraviolet status bar, and the amber
mention bar as the one warm light.

![The demo room in the neon theme](media/themes/neon.png)

### `fathom`

Deep water: surface-blue names, sand mods, aqua self, pink DMs and a
lagoon-cyan bar, so the orange mention bar is the only warm thing on
screen.

![The demo room in the fathom theme](media/themes/fathom.png)

### `phosphor`

A green CRT with an amber second gun: green names, amber mods, ice-blue
self, rose DMs.

![The demo room in the phosphor theme](media/themes/phosphor.png)

## Light terminals

### `ngchat-light`

ngchat darkened until it reads on white. The default on a light
terminal.

![The demo room in the ngchat-light theme](media/themes/ngchat-light.png)

### `inkwell`

A fountain pen and a red pencil: ink-blue names, teal mods, violet self,
red-orange DMs, a blue-black bar. The plainest light theme, for long
sessions.

![The demo room in the inkwell theme](media/themes/inkwell.png)

### `orchard`

Leaves, fruit and bark: leaf-green names, plum mods, sky-blue self,
persimmon DMs, a bark-brown bar.

![The demo room in the orchard theme](media/themes/orchard.png)

### `orchid`

neon in daylight: violet names, teal mods, green self, hot-magenta DMs
and a magenta-purple bar.

![The demo room in the orchid theme](media/themes/orchid.png)

### `newsprint`

A one-color press with spot inks: names in charcoal with no hue at all,
so color only marks something happening. Mods in cyan, DMs in magenta,
the bar in press black.

![The demo room in the newsprint theme](media/themes/newsprint.png)
