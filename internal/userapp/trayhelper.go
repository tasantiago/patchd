//go:build !windows

package userapp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"time"
)

// O ícone por um processo auxiliar (a barra de menus do Mac, tray_darwin.go): o auxiliar mostra
// o ícone e o menu e conversa com a Central por linhas. Ele escreve "pronto" quando o ícone
// apareceu, "abrir" e "sair" nos cliques do menu; a Central escreve {"tip": "..."} com o
// estado da "Minha Proteção". Fechar a entrada dele encerra o ícone. Os avisos vão pelas
// notificações do sistema (desktopNotify).

// helperReady: quanto o auxiliar tem para mostrar o ícone.
var helperReady = 15 * time.Second

func runHelperTray(ctx context.Context, opts TrayOptions, argv []string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) // #nosec G204 -- caminho fixo; o script é do agente
	cmd.WaitDelay = 3 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return ErrNoTray
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ErrNoTray
	}
	if err := cmd.Start(); err != nil {
		return ErrNoTray
	}
	exited := make(chan error, 1)
	lines := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			lines <- strings.TrimSpace(sc.Text())
		}
		close(lines)
	}()
	go func() { exited <- cmd.Wait() }()
	stop := func() {
		_ = stdin.Close() // o auxiliar encerra com o fim da entrada
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
			cancel()
			<-exited
		}
	}

	// Até o "pronto": sem ele, não há ícone (a Central segue sem ele).
	timer := time.NewTimer(helperReady)
	defer timer.Stop()
ready:
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				<-exited
				return ErrNoTray
			}
			if l == "pronto" {
				break ready
			}
		case <-timer.C:
			stop()
			return ErrNoTray
		case <-ctx.Done():
			stop()
			return nil
		}
	}

	notices := opts.Notices
	for {
		select {
		case <-ctx.Done():
			stop()
			return nil
		case l, ok := <-lines:
			if !ok {
				// O auxiliar caiu: a Central segue sem ícone.
				<-exited
				return ErrNoTray
			}
			switch l {
			case "abrir":
				if opts.Open != nil {
					opts.Open("")
				}
			case "sair":
				stop()
				return nil
			}
		case n, ok := <-notices:
			if !ok {
				notices = nil
				continue
			}
			if n.Tip != "" {
				writeHelper(stdin, map[string]string{"tip": n.Tip})
			}
			if title, text := noticeText(n); text != "" {
				desktopNotify(ctx, title, text)
			}
		}
	}
}

func writeHelper(w io.Writer, msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		return
	}
	_, _ = w.Write(append(b, '\n'))
}

// macMenuScript: o auxiliar da barra de menus do Mac, em JavaScript for Automation (osascript
// -l JavaScript), sem cgo: o NSStatusItem com o escudo (o símbolo do sistema, como modelo, que
// segue o modo claro e o escuro), o menu "Abrir"/"Fechar este ícone" e o texto ao passar o
// mouse. Lê a entrada sem travar o laço da aplicação (readInBackgroundAndNotify).
func macMenuScript(title string) string {
	t, _ := json.Marshal(title) // um literal de texto válido em JavaScript (o json escapa U+2028/9)
	return `const TITLE = ` + string(t) + `;
ObjC.import('Cocoa');
function out(s) {
	$.NSFileHandle.fileHandleWithStandardOutput.writeData($(s + "\n").dataUsingEncoding($.NSUTF8StringEncoding));
}
const app = $.NSApplication.sharedApplication;
app.setActivationPolicy($.NSApplicationActivationPolicyAccessory);
let buffer = '';
let item = null;
function handle(line) {
	try {
		const m = JSON.parse(line);
		if (typeof m.tip === 'string') {
			item.button.setToolTip(m.tip ? TITLE + "\n" + m.tip : TITLE);
		}
	} catch (e) {}
}
ObjC.registerSubclass({
	name: 'PatchdCentralMenu',
	methods: {
		'abrir:': { types: ['void', ['id']], implementation: function (sender) { out('abrir'); } },
		'sair:': { types: ['void', ['id']], implementation: function (sender) { out('sair'); } },
		'leu:': {
			types: ['void', ['id']],
			implementation: function (note) {
				const data = note.userInfo.objectForKey($.NSFileHandleNotificationDataItem);
				if (data.isNil() || data.length === 0) {
					app.terminate(null);
					return;
				}
				buffer += ObjC.unwrap($.NSString.alloc.initWithDataEncoding(data, $.NSUTF8StringEncoding));
				let i;
				while ((i = buffer.indexOf("\n")) >= 0) {
					handle(buffer.slice(0, i));
					buffer = buffer.slice(i + 1);
				}
				$.NSFileHandle.fileHandleWithStandardInput.readInBackgroundAndNotify;
			}
		}
	}
});
const target = $.PatchdCentralMenu.alloc.init;
item = $.NSStatusBar.systemStatusBar.statusItemWithLength($.NSVariableStatusItemLength);
const img = $.NSImage.imageWithSystemSymbolNameAccessibilityDescription('checkmark.shield', TITLE);
if (img.isNil()) {
	item.button.setTitle('🛡');
} else {
	img.setTemplate(true);
	item.button.setImage(img);
}
item.button.setToolTip(TITLE);
const menu = $.NSMenu.alloc.init;
const open = $.NSMenuItem.alloc.initWithTitleActionKeyEquivalent('Abrir ' + TITLE, 'abrir:', '');
open.setTarget(target);
menu.addItem(open);
menu.addItem($.NSMenuItem.separatorItem);
const quit = $.NSMenuItem.alloc.initWithTitleActionKeyEquivalent('Fechar este ícone', 'sair:', '');
quit.setTarget(target);
menu.addItem(quit);
item.setMenu(menu);
const stdin = $.NSFileHandle.fileHandleWithStandardInput;
$.NSNotificationCenter.defaultCenter.addObserverSelectorNameObject(target, 'leu:', $.NSFileHandleReadCompletionNotification, stdin);
stdin.readInBackgroundAndNotify;
out('pronto');
app.run;
`
}
