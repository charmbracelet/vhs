[English](./README.md) | 简体中文

# VHS

<p>
  <img src="https://user-images.githubusercontent.com/42545625/198402537-12ca2f6c-0779-4eb8-a67c-8db9cb3df13c.png#gh-dark-mode-only" width="500" />
  <img src="https://user-images.githubusercontent.com/42545625/198402542-a305f669-a05a-4d91-b18b-ca76e72b655a.png#gh-light-mode-only" width="500" />
  <br>
  <a href="https://github.com/charmbracelet/vhs/releases"><img src="https://img.shields.io/github/release/charmbracelet/vhs.svg" alt="Latest Release"></a>
  <a href="https://pkg.go.dev/github.com/charmbracelet/vhs?tab=doc"><img src="https://godoc.org/github.com/golang/gddo?status.svg" alt="Go Docs"></a>
  <a href="https://github.com/charmbracelet/vhs/actions"><img src="https://github.com/charmbracelet/vhs/workflows/build/badge.svg" alt="Build Status"></a>
</p>

用代码编写终端 GIF，用于集成测试以及演示你的命令行工具。

<img alt="Welcome to VHS" src="https://stuff.charm.sh/vhs/examples/neofetch_3.gif" width="600" />

上面的示例由 VHS 生成（[查看源码](./examples/neofetch/neofetch.tape)）。

<a id="tutorial"></a>
## 快速上手

开始之前，请先[安装 VHS](#installation) 并新建一个 `.tape` 文件。

```sh
vhs new demo.tape
```

用你喜欢的 `$EDITOR` 打开这个 `.tape` 文件。

```sh
vim demo.tape
```

Tape 文件由一系列[命令](#vhs-command-reference)组成。这些命令是 VHS 在其虚拟终端上执行的操作指令。所有可用命令的完整列表见[命令参考](#vhs-command-reference)。

```tape
# Where should we write the GIF?
Output demo.gif

# Set up a 1200x600 terminal with 46px font.
Set FontSize 46
Set Width 1200
Set Height 600

# Type a command in the terminal.
Type "echo 'Welcome to VHS!'"

# Pause for dramatic effect...
Sleep 500ms

# Run the command by pressing enter.
Enter

# Admire the output for a bit.
Sleep 5s
```

编写完成后，保存文件并交给 VHS 执行。

```sh
vhs demo.tape
```

大功告成！你应该会在当前目录中看到一个名为 `demo.gif`（或你在 `Output` 中指定的任意名称）的新文件。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/demo.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/demo.gif">
  <img width="600" alt="A GIF produced by the VHS code above" src="https://stuff.charm.sh/vhs/examples/demo.gif">
</picture>

更多示例请参阅 [`examples/`](https://github.com/charmbracelet/vhs/tree/main/examples) 目录。

<a id="installation"></a>
## 安装

> [!NOTE]
> VHS 需要预先安装 [`ffmpeg`](https://ffmpeg.org) 并确保它位于 `PATH` 中。

使用包管理器安装：

```sh
# macOS or Linux
brew install vhs

# Arch Linux (btw)
pacman -S vhs

# Nix
nix-env -iA nixpkgs.vhs

# Windows using scoop
scoop install vhs
```

或者，使用 Docker 直接运行 VHS（依赖已包含在内）：

```sh
docker run --rm -v $PWD:/vhs ghcr.io/charmbracelet/vhs <cassette>.tape
```

或者，下载安装包：

- [Packages][releases] 提供 Debian 和 RPM 格式
- [Binaries][releases] 提供 Linux、macOS 和 Windows 平台的可执行文件

或者，直接用 `go` 安装：

```sh
go install github.com/charmbracelet/vhs@latest
```

<details>
<summary>Windows、Debian、Ubuntu、Fedora、RHEL、Void 安装说明</summary>

- Debian / Ubuntu

```sh
# Debian/Ubuntu
sudo mkdir -p /etc/apt/keyrings
curl -fsSL https://repo.charm.sh/apt/gpg.key | sudo gpg --dearmor -o /etc/apt/keyrings/charm.gpg
echo "deb [signed-by=/etc/apt/keyrings/charm.gpg] https://repo.charm.sh/apt/ * *" | sudo tee /etc/apt/sources.list.d/charm.list
sudo apt update && sudo apt install vhs ffmpeg
```

- Fedora / RHEL

```sh
echo '[charm]
name=Charm
baseurl=https://repo.charm.sh/yum/
enabled=1
gpgcheck=1
gpgkey=https://repo.charm.sh/yum/gpg.key' | sudo tee /etc/yum.repos.d/charm.repo
sudo yum install vhs ffmpeg
```

- Void

```sh
sudo xbps-install vhs
```

- Windows

```sh
winget install charmbracelet.vhs
# or scoop
scoop install vhs
```

</details>

[releases]: https://github.com/charmbracelet/vhs/releases

<a id="record-tapes"></a>
## 录制 Tape

VHS 可以根据你在终端中的操作自动生成 tape 文件！

要录制 tape 文件，请运行：

```bash
vhs record > cassette.tape
```

执行你想要的任意操作，然后 `exit` 退出终端会话即可停止录制。你可能需要手动编辑生成的 `.tape` 文件，以添加设置或修改动作。之后就可以生成 GIF 了：

```bash
vhs cassette.tape
```

<a id="publish-tapes"></a>
## 发布 Tape

VHS 允许你将 GIF 发布到我们的服务器，方便与朋友和同事分享。指定要分享的文件，然后使用 `publish` 子命令托管到 `vhs.charm.sh`。输出会提供浏览器、HTML 和 Markdown 形式的分享链接。

```bash
vhs publish demo.gif
```

<a id="the-vhs-server"></a>
## VHS 服务器

VHS 内置了一个 SSH 服务器！自行部署 VHS 后，你可以像本地安装一样访问它。VHS 可以使用宿主机上的命令和应用程序，因此无需在自己机器上安装它们。

启动服务器：

```sh
vhs serve
```

<details>
<summary>配置选项</summary>

- `VHS_PORT`：监听端口（`1976`）
- `VHS_HOST`：监听主机（`localhost`）
- `VHS_GID`：运行服务器的组 ID（当前用户的 GID）
- `VHS_UID`：运行服务器的用户 ID（当前用户的 UID）
- `VHS_KEY_PATH`：要使用的 SSH 密钥路径（`.ssh/vhs_ed25519`）
- `VHS_AUTHORIZED_KEYS_PATH`：authorized keys 文件路径（默认为空，即公开访问）

</details>

然后，只需在另一台机器上通过 `ssh` 访问 VHS：

```sh
ssh vhs.example.com < demo.tape > demo.gif
```

<a id="vhs-command-reference"></a>
## VHS 命令参考

> [!NOTE]
> 你可以在命令行中通过 `vhs manual` 查看所有 VHS 文档。

VHS 命令可分为以下几类基本类型：

- [`Output <path>`](#output)：指定输出文件
- [`Require <program>`](#require)：指定 tape 文件所需的程序
- [`Set <Setting> Value`](#settings)：设置录制参数
- [`Type "<characters>"`](#type)：模拟键入
- [`Left`](#arrow-keys) [`Right`](#arrow-keys) [`Up`](#arrow-keys) [`Down`](#arrow-keys)：方向键
- [`Backspace`](#backspace) [`Enter`](#enter) [`Tab`](#tab) [`Space`](#space)：特殊按键
- [`ScrollUp`](#scroll-up--down) [`ScrollDown`](#scroll-up--down)：滚动终端视口
- [`Ctrl[+Alt][+Shift]+<char>`](#ctrl)：按下 Control 加按键和/或修饰键
- [`Sleep <time>`](#sleep)：等待一段时间
- [`Wait[+Screen][+Line] /regex/`](#wait)：等待特定条件
- [`Hide`](#hide)：在输出中隐藏命令
- [`Show`](#show)：停止隐藏命令
- [`Screenshot`](#screenshot)：对当前帧截图
- [`Copy/Paste`](#copy--paste)：从剪贴板复制和粘贴文本
- [`Source`](#source)：引入另一个 tape 文件中的命令
- [`Env <Key> Value`](#env)：设置环境变量

<a id="output"></a>
### Output

`Output` 命令用于指定渲染结果的位置和文件格式。一个 tape 文件中可以指定多个输出，VHS 会将它们分别渲染到对应位置。

```tape
Output out.gif
Output out.mp4
Output out.webm
Output frames/ # a directory of frames as a PNG sequence
```

<a id="require"></a>
### Require

`Require` 命令用于指定 tape 文件的依赖。当 `$PATH` 中缺少所需程序时，它可以让 VHS 尽早失败，因为此时可以确定 VHS 的执行无法达到预期效果。

`Require` 命令必须定义在 tape 文件顶部，位于任何非设置、非输出命令之前。

```tape
# A tape file that requires gum and glow to be in the $PATH
Require gum
Require glow
```

<a id="settings"></a>
### Settings 设置

`Set` 命令用于更改终端的全局属性，例如字体设置、窗口尺寸以及 GIF 输出位置。

设置必须写在 tape 文件顶部。除 `TypingSpeed` 外，任何出现在非设置、非输出命令之后的设置都会被忽略。

<a id="set-shell"></a>
#### Set Shell 设置 Shell

使用 `Set Shell <shell>` 命令设置 Shell。

```tape
Set Shell fish
```

<a id="set-font-size"></a>
#### Set Font Size 设置字号

使用 `Set FontSize <number>` 命令设置字号。

```tape
Set FontSize 10
Set FontSize 20
Set FontSize 40
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/font-size-10.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/font-size-10.gif">
  <img width="600" alt="Example of setting the font size to 10 pixels" src="https://stuff.charm.sh/vhs/examples/font-size-10.gif">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/font-size-20.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/font-size-20.gif">
  <img width="600" alt="Example of setting the font size to 20 pixels" src="https://stuff.charm.sh/vhs/examples/font-size-20.gif">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/font-size-40.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/font-size-40.gif">
  <img width="600" alt="Example of setting the font size to 40 pixels" src="https://stuff.charm.sh/vhs/examples/font-size-40.gif">
</picture>

<a id="set-font-family"></a>
#### Set Font Family 设置字体族

使用 `Set FontFamily "<font>"` 命令设置字体族。

```tape
Set FontFamily "Monoflow"
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/font-family.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/font-family.gif">
  <img width="600" alt="Example of changing the font family to Monoflow" src="https://stuff.charm.sh/vhs/examples/font-family.gif">
</picture>

<a id="set-width"></a>
#### Set Width 设置宽度

使用 `Set Width` 命令设置终端宽度。

```tape
Set Width 300
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/width.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/width.gif">
  <img width="300" alt="Example of changing the width of the terminal" src="https://stuff.charm.sh/vhs/examples/width.gif">
</picture>

<a id="set-height"></a>
#### Set Height 设置高度

使用 `Set Height` 命令设置终端高度。

```tape
Set Height 1000
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/height.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/height.gif">
  <img width="300" alt="Example of changing the height of the terminal" src="https://stuff.charm.sh/vhs/examples/height.gif">
</picture>

<a id="set-columns"></a>
#### Set Columns 设置列数

使用 `Set Columns` 命令以列数（字符单元格数）设置终端宽度。VHS 会根据当前字体设置（`FontSize`、`FontFamily`、`LetterSpacing`）加上 `Padding`/`Margin` 推算出最终的像素宽度。

```tape
Set Columns 100
```

`Set Columns` 不能与 `Set Width` 同时使用——只能选其一来控制终端宽度。它可以与 `Set Height` 或 `Set Rows` 自由组合以控制高度。

<a id="set-rows"></a>
#### Set Rows 设置行数

使用 `Set Rows` 命令以行数（字符单元格数）设置终端高度。VHS 会根据当前字体设置（`FontSize`、`FontFamily`、`LineHeight`）加上 `Padding`/`Margin`/`WindowBar` 推算出最终的像素高度。

```tape
Set Rows 40
```

`Set Rows` 不能与 `Set Height` 同时使用——只能选其一来控制终端高度。它可以与 `Set Width` 或 `Set Columns` 自由组合以控制宽度。

<a id="set-letter-spacing"></a>
#### Set Letter Spacing 设置字符间距

使用 `Set LetterSpacing` 命令设置字符之间的间距（字距调整）。

```tape
Set LetterSpacing 20
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/letter-spacing.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/letter-spacing.gif">
  <img width="600" alt="Example of changing the letter spacing to 20 pixels between characters" src="https://stuff.charm.sh/vhs/examples/letter-spacing.gif">
</picture>

<a id="set-line-height"></a>
#### Set Line Height 设置行高

使用 `Set LineHeight` 命令设置行间距。

```tape
Set LineHeight 1.8
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/line-height.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/line-height.gif">
  <img width="600" alt="Example of changing the line height to 1.8" src="https://stuff.charm.sh/vhs/examples/line-height.gif">
</picture>

<a id="set-typing-speed"></a>
#### Set Typing Speed 设置打字速度

```tape
Set TypingSpeed 500ms # 500ms
Set TypingSpeed 1s    # 1s
```

设置每次按键之间的间隔秒数。例如，打字速度为 `0.1` 时，每输入一个字符之间会有 `0.1s`（`100ms`）的延迟。

此设置也可以通过 `@<time>` 语法在单条命令中覆盖。

```tape
Set TypingSpeed 0.1
Type "100ms delay per character"
Type@500ms "500ms delay per character"
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/typing-speed.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/typing-speed.gif">
  <img width="600" alt="Example of using the Type command in VHS" src="https://stuff.charm.sh/vhs/examples/typing-speed.gif">
</picture>

<a id="set-theme"></a>
#### Set Theme 设置主题

使用 `Set Theme` 命令设置终端主题。主题值应为包含基础 16 色以及前景色与背景色的 JSON 字符串。

```tape
Set Theme { "name": "Whimsy", "black": "#535178", "red": "#ef6487", "green": "#5eca89", "yellow": "#fdd877", "blue": "#65aef7", "magenta": "#aa7ff0", "cyan": "#43c1be", "white": "#ffffff", "brightBlack": "#535178", "brightRed": "#ef6487", "brightGreen": "#5eca89", "brightYellow": "#fdd877", "brightBlue": "#65aef7", "brightMagenta": "#aa7ff0", "brightCyan": "#43c1be", "brightWhite": "#ffffff", "background": "#29283b", "foreground": "#b3b0d6", "selection": "#3d3c58", "cursor": "#b3b0d6" }
```

<img alt="Example of changing the theme to Whimsy" src="https://stuff.charm.sh/vhs/examples/theme.gif" width="600" />

也可以按名称设置主题：

```tape
Set Theme "Catppuccin Frappe"
```

运行 `vhs themes` 或查看 [THEMES.md](./THEMES.md) 以获取完整列表。

<a id="set-padding"></a>
#### Set Padding 设置内边距

使用 `Set Padding` 命令设置终端画面的内边距（单位：像素）。

```tape
Set Padding 0
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/padding.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/padding.gif">
  <img width="600" alt="Example of setting the padding" src="https://stuff.charm.sh/vhs/examples/padding.gif">
</picture>

<a id="set-margin"></a>
#### Set Margin 设置外边距

使用 `Set Margin` 命令设置视频的外边距（单位：像素）。

```tape
Set Margin 60
Set MarginFill "#6B50FF"
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://vhs.charm.sh/vhs-1miKMtNHenh7O4sv76TMwG.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://vhs.charm.sh/vhs-1miKMtNHenh7O4sv76TMwG.gif">
  <img width="600" alt="Example of setting the margin" src="https://vhs.charm.sh/vhs-1miKMtNHenh7O4sv76TMwG.gif">
</picture>

<a id="set-window-bar"></a>
#### Set Window Bar 设置窗口标题栏

使用 `Set WindowBar` 命令设置终端窗口的标题栏样式（`Colorful`、`ColorfulRight`、`Rings`、`RingsRight`）。

```tape
Set WindowBar Colorful
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://vhs.charm.sh/vhs-4VgviCu38DbaGtbRzhtOUI.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://vhs.charm.sh/vhs-4VgviCu38DbaGtbRzhtOUI.gif">
  <img width="600" alt="Example of setting the margin" src="https://vhs.charm.sh/vhs-4VgviCu38DbaGtbRzhtOUI.gif">
</picture>

<a id="set-border-radius"></a>
#### Set Border Radius 设置圆角半径

使用 `Set BorderRadius` 命令设置终端窗口的圆角半径（单位：像素）。

```tape
# You'll likely want to add a Margin + MarginFill if you use BorderRadius.
Set Margin 20
Set MarginFill "#674EFF"
Set BorderRadius 10
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://vhs.charm.sh/vhs-4nYoy6IsUKmleJANG7N1BH.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://vhs.charm.sh/vhs-4nYoy6IsUKmleJANG7N1BH.gif">
  <img width="400" alt="Example of setting the margin" src="https://vhs.charm.sh/vhs-4nYoy6IsUKmleJANG7N1BH.gif">
</picture>

<a id="set-framerate"></a>
#### Set Framerate 设置帧率

使用 `Set Framerate` 命令设置 VHS 捕获帧的速率。

```tape
Set Framerate 60
```

<a id="set-playback-speed"></a>
#### Set Playback Speed 设置播放速度

设置最终渲染结果的播放速度。

```tape
Set PlaybackSpeed 0.5 # Make output 2 times slower
Set PlaybackSpeed 1.0 # Keep output at normal speed (default)
Set PlaybackSpeed 2.0 # Make output 2 times faster
```

<a id="set-loop-offset"></a>
#### Set Loop Offset 设置循环起始偏移

设置 GIF 循环开始的位置偏移量。这可以让 GIF 的第一帧（通常用于预览）更有趣。

```tape
Set LoopOffset 5 # Start the GIF at the 5th frame
Set LoopOffset 50% # Start the GIF halfway through
```

<a id="set-cursor-blink"></a>
#### Set Cursor Blink 设置光标闪烁

设置光标是否闪烁，默认开启。

```tape
Set CursorBlink false
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://vhs.charm.sh/vhs-3rMCb80VEkaDdTOJMCrxKy.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://vhs.charm.sh/vhs-3rMCb80VEkaDdTOJMCrxKy.gif">
  <img width="600" alt="Example of setting the cursor blink." src="https://vhs.charm.sh/vhs-3rMCb80VEkaDdTOJMCrxKy.gif">
</picture>

<a id="type"></a>
### Type 输入文本

使用 `Type` 模拟按键，也就是说，你可以用 `Type` 编写在终端中键入内容的脚本。`Type` 既适合输入命令，也适合与终端中的交互式提示和 TUI 交互。该命令接受一个字符串参数，表示要输入的字符。

你可以通过 [`Set TypingSpeed`](#set-typing-speed) 设置标准打字速度，也可以用 `@time` 参数在局部覆盖它。

```tape
# Type something
Type "Whatever you want"

# Type something really slowly!
Type@500ms "Slow down there, partner."
```

使用反引号转义单引号和双引号。

```tape
Type `VAR="Escaped"`
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/type.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/type.gif">
  <img width="600" alt="Example of using the Type command in VHS" src="https://stuff.charm.sh/vhs/examples/type.gif">
</picture>

<a id="keys"></a>
### Keys 按键

按键命令接受可选的 `@<time>` 和可选的重复次数 `count`，用于每隔 `<time>` 重复按下该按键。

```
Key[@<time>] [count]
```

<a id="backspace"></a>
#### Backspace 退格键

使用 `Backspace` 命令按下退格键。

```tape
Backspace 18
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/backspace.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/backspace.gif">
  <img width="600" alt="Example of pressing the Backspace key 18 times" src="https://stuff.charm.sh/vhs/examples/backspace.gif">
</picture>

<a id="ctrl"></a>
#### Ctrl 控制键

你可以使用 `Ctrl` 命令使用 Control 修饰键并发送组合控制序列。

```tape
Ctrl+R
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/ctrl.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/ctrl.gif">
  <img width="600" alt="Example of pressing the Ctrl+R key to reverse search" src="https://stuff.charm.sh/vhs/examples/ctrl.gif">
</picture>

<a id="enter"></a>
#### Enter 回车键

使用 `Enter` 命令按下回车键。

```tape
Enter 2
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/enter.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/enter.gif">
  <img width="600" alt="Example of pressing the Enter key twice" src="https://stuff.charm.sh/vhs/examples/enter.gif">
</picture>

<a id="arrow-keys"></a>
#### Arrow Keys 方向键

使用 `Up`、`Down`、`Left`、`Right` 命令按下相应的方向键。

```tape
Up 2
Down 2
Left
Right
Left
Right
Type "B"
Type "A"
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/arrow.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/arrow.gif">
  <img width="600" alt="Example of pressing the arrow keys to navigate text" src="https://stuff.charm.sh/vhs/examples/arrow.gif">
</picture>

<a id="tab"></a>
#### Tab 制表键

使用 `Tab` 命令输入制表符（Tab）。

```tape
Tab@500ms 2
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/tab.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/tab.gif">
  <img width="600" alt="Example of pressing the tab key twice for autocomplete" src="https://stuff.charm.sh/vhs/examples/tab.gif">
</picture>

<a id="space"></a>
#### Space 空格键

使用 `Space` 命令按下空格键。

```tape
Space 10
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/space.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/space.gif">
  <img width="600" alt="Example of pressing the space key" src="https://stuff.charm.sh/vhs/examples/space.gif">
</picture>

<a id="page-up--down"></a>
#### Page Up / Down 翻页键

使用 `PageUp` 或 `PageDown` 命令按下 Page Up / Page Down 键。

```tape
PageUp 3
PageDown 5
```

<a id="scroll-up--down"></a>
#### Scroll Up / Down 上下滚动

使用 `ScrollUp` 和 `ScrollDown` 直接滚动终端视口。
这两个命令与其他可重复按键命令一样，使用相同的可选 `@<time>` 与重复次数形式：`ScrollUp[@<time>] [count]`。

```tape
ScrollUp 10
ScrollDown 4
ScrollDown@100ms 12
```

<a id="wait"></a>
### Wait 等待

`Wait` 命令可让你等待屏幕上出现指定内容。当你需要等待某个耗时不确定的操作完成，同时又要把它（如加载动画或加载状态）包含在录制中时，这个命令非常有用。
该命令接受一个正则表达式作为参数，并可选择设置等待时长，以及是检查整个屏幕还是只检查最后一行（范围）。

```tape
Wait
Wait            /World/
Wait+Screen     /World/
Wait+Line       /World/
Wait@10ms       /World/
Wait+Line@10ms  /World/
```

默认正则表达式为 `/>$/`，等待超时为 `15s`，默认范围为 `Line`（最后一行）。

<a id="sleep"></a>
### Sleep 休眠

`Sleep` 命令可让你在不与终端交互的情况下继续捕获帧。当你需要等待某个操作完成，同时又要把它（如加载动画或加载状态）包含在录制中时，这个命令非常有用。
该命令接受一个以秒为单位的数字参数。

```tape
Sleep 0.5   # 500ms
Sleep 2     # 2s
Sleep 100ms # 100ms
Sleep 1s    # 1s
```

<a id="hide"></a>
### Hide 隐藏

`Hide` 命令让 VHS 停止捕获帧，可用于暂停录制以执行不希望出现在画面中的命令。

```tape
Hide
```

该命令适合执行录制 GIF 所需的准备和清理工作，例如构建最新版二进制文件，以及在演示录制完成后删除该二进制文件。

```tape
Output example.gif

# Setup
Hide
Type "go build -o example . && clear"
Enter
Show

# Recording...
Type 'Running ./example'
...
Enter

# Cleanup
Hide
Type 'rm example'
Enter
```

<a id="show"></a>
### Show 显示

`Show` 命令让 VHS 重新开始捕获帧，通常在 `Hide` 命令之后用于恢复输出画面的录制。

```tape
Hide
Type "You won't see this being typed."
Show
Type "You will see this being typed."
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://stuff.charm.sh/vhs/examples/hide.gif">
  <source media="(prefers-color-scheme: light)" srcset="https://stuff.charm.sh/vhs/examples/hide.gif">
  <img width="600" alt="Example of typing something while hidden" src="https://stuff.charm.sh/vhs/examples/hide.gif">
</picture>

<a id="screenshot"></a>
### Screenshot 截图

`Screenshot` 命令捕获当前帧（PNG 格式）。

```tape
# At any point...
Screenshot examples/screenshot.png
```

<a id="copy--paste"></a>
### Copy / Paste 复制 / 粘贴

`Copy` 和 `Paste` 用于从剪贴板复制和粘贴字符串。

```tape
Copy "https://github.com/charmbracelet"
Type "open "
Sleep 500ms
Paste
```

<a id="env"></a>
### Env 环境变量

`Env` 命令通过键值对设置环境变量。

```tape
Env HELLO "WORLD"

Type "echo $HELLO"
Enter
Sleep 1s
```

<a id="source"></a>
### Source 引入文件

`Source` 命令可让你执行另一个 tape 文件中的命令。

```tape
Source config.tape
```

---

<a id="continuous-integration"></a>
## 持续集成

你可以使用官方的 VHS GitHub Action 将 VHS 接入 CI 流水线，让 GIF 始终保持最新：

> [⚙️ charmbracelet/vhs-action](https://github.com/charmbracelet/vhs-action)

VHS 也可用于集成测试。使用 `.txt` 或 `.ascii` 输出可生成黄金文件（golden files）。将这些文件保存在 Git 仓库中，即可确保同一 tape 文件多次运行之间不产生差异。

```tape
Output golden.ascii
```

<a id="syntax-highlighting"></a>
## 语法高亮

对于支持 tree-sitter 语法高亮的编辑器，可以使用适用于 `.tape` 文件的 tree-sitter 语法：

> [🌳 charmbracelet/tree-sitter-vhs](https://github.com/charmbracelet/tree-sitter-vhs)

它与 Neovim、Emacs 等编辑器搭配使用效果很好！

<a id="contributing"></a>
## 参与贡献

请参阅[贡献指南][contribute]。

[contribute]: https://github.com/charmbracelet/vhs/contribute

<a id="feedback"></a>
## 反馈

我们很乐意听取你对这个项目的想法，欢迎随时联系我们！

- [Twitter](https://twitter.com/charmcli)
- [The Fediverse](https://mastodon.social/@charmcli)
- [Discord](https://charm.sh/chat)

<a id="license"></a>
## 许可证

[MIT](https://github.com/charmbracelet/vhs/raw/main/LICENSE)

---

Part of [Charm](https://charm.sh).

<a href="https://charm.sh/">
  <img
    alt="The Charm logo"
    width="400"
    src="https://stuff.charm.sh/charm-badge.jpg"
  />
</a>

Charm热爱开源 • Charm loves open source
