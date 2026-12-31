package posturescan

import (
	"context"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/wevt"
	"github.com/tasantiago/patchd/internal/wincom"
)

var (
	netapi32                    = windows.NewLazySystemDLL("netapi32.dll")
	procNetLocalGroupGetMembers = netapi32.NewProc("NetLocalGroupGetMembers")
)

// Chaves do Registro lidas. A política (GPO) vence a configuração local.
const (
	regTS        = `SYSTEM\CurrentControlSet\Control\Terminal Server`
	regTSPolicy  = `SOFTWARE\Policies\Microsoft\Windows NT\Terminal Services`
	regFirewall  = `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\`
	regFWPolicy  = `SOFTWARE\Policies\Microsoft\WindowsFirewall\`
	regWinlogon  = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon`
	regSystemPol = `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`
)

// dword lê um valor numérico do HKLM; ok false: não existe.
func dword(key, name string) (uint64, bool) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	return v, err == nil
}

// firstDword: o primeiro valor que existe, na ordem dada (a política antes).
func firstDword(name string, keys ...string) (uint64, bool) {
	for _, k := range keys {
		if v, ok := dword(k, name); ok {
			return v, true
		}
	}
	return 0, false
}

// hasValue: o valor existe e não está vazio. O conteúdo não sai daqui.
func hasValue(key, name string) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	return err == nil && v != ""
}

func keyExists(key string) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	_ = k.Close()
	return true
}

func rowInt(v any) int64 {
	switch n := v.(type) {
	case int32:
		return int64(n)
	case int64:
		return n
	case uint32:
		return int64(n)
	case int16:
		return int64(n)
	case uint16:
		return int64(n)
	case uint8:
		return int64(n)
	}
	return -1
}

func rowText(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }

func collect(ctx context.Context, run platform.Runner, p *protocol.Posture) []error {
	return steps(map[string]func() error{
		"tentativas de senha": func() error {
			exe, err := windows.GetSystemDirectory()
			if err != nil {
				return err
			}
			out, err := run.Run(ctx, exe+`\wevtutil.exe`, "qe", "Security", "/q:*[System[EventID=4625 and TimeCreated[timediff(@SystemTime) <= 86400000]]]",
				"/f:XML", "/rd:true", fmt.Sprintf("/c:%d", guessRead), "/uni:true")
			if err != nil {
				return err
			}
			p.Guesses, p.GuessesKnown = groupFailures(winFailures(wevt.Parse(wevt.Decode(out)))), true
			return nil
		},
		"BitLocker":       func() error { return bitlocker(ctx, p) },
		"antivírus":       func() error { return antivirus(ctx, p) },
		"administradores": func() error { return admins(p) },
		"firewall": func() error {
			on := true
			f := &protocol.PostureFirewall{Name: "Firewall do Windows"}
			for _, pr := range [][2]string{{"DomainProfile", "domínio"}, {"StandardProfile", "privada"}, {"PublicProfile", "pública"}} {
				keys := []string{regFWPolicy + pr[0], regFirewall + pr[0]}
				if pr[0] == "StandardProfile" { // na política, o perfil privado também aparece como PrivateProfile
					keys = append([]string{regFWPolicy + "PrivateProfile"}, keys...)
				}
				if v, ok := firstDword("EnableFirewall", keys...); ok && v == 0 {
					on = false
					f.Off = append(f.Off, pr[1])
				}
			}
			if start, ok := dword(`SYSTEM\CurrentControlSet\Services\mpssvc`, "Start"); ok && start == 4 {
				on = false
				f.Off = []string{"serviço desativado"}
			}
			f.Enabled = &on
			p.Firewall = f
			return nil
		},
		"registro": func() error {
			deny, ok := firstDword("fDenyTSConnections", regTSPolicy, regTS)
			p.RDP = ptr(ok && deny == 0)
			if nla, ok := firstDword("UserAuthentication", regTSPolicy, regTS+`\WinStations\RDP-Tcp`); ok {
				p.NLA = ptr(nla == 1)
			}
			k, err := registry.OpenKey(registry.LOCAL_MACHINE, regWinlogon, registry.QUERY_VALUE|registry.WOW64_64KEY)
			if err != nil {
				return err
			}
			auto, _, _ := k.GetStringValue("AutoAdminLogon")
			_ = k.Close()
			p.AutoLogon = ptr(auto == "1")
			p.AutoLogonPassword = ptr(hasValue(regWinlogon, "DefaultPassword"))
			lua, ok := dword(regSystemPol, "EnableLUA")
			p.UAC = ptr(!ok || lua != 0)
			if v, ok := dword(regSystemPol, "InactivityTimeoutSecs"); ok && v < 1<<31 {
				p.LockSecs = ptr(int(v)) // #nosec G115 -- conferido acima
			} else {
				p.LockSecs = ptr(0)
			}
			dig, _ := dword(`SYSTEM\CurrentControlSet\Control\SecurityProviders\WDigest`, "UseLogonCredential")
			p.WDigest = ptr(dig == 1)
			ppl, _ := dword(`SYSTEM\CurrentControlSet\Control\Lsa`, "RunAsPPL")
			p.LSA = ptr(ppl == 1 || ppl == 2)
			laps, _ := firstDword("AdmPwdEnabled", `SOFTWARE\Policies\Microsoft Services\AdmPwd`)
			dir, _ := firstDword("BackupDirectory", `SOFTWARE\Microsoft\Policies\LAPS`, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\LAPS`)
			p.LAPS = ptr(laps == 1 || dir == 1 || dir == 2)
			// O SMBv1: o cliente é o driver mrxsmb10 (some com o recurso removido); o servidor,
			// o valor SMB1 (ausente, vale o recurso instalado).
			client := false
			if start, ok := dword(`SYSTEM\CurrentControlSet\Services\mrxsmb10`, "Start"); ok {
				client = start != 4
			}
			srv, has := dword(`SYSTEM\CurrentControlSet\Services\LanmanServer\Parameters`, "SMB1")
			p.SMB1 = ptr(client || has && srv != 0)
			return nil
		},
		"SSH": func() error {
			start, ok := dword(`SYSTEM\CurrentControlSet\Services\sshd`, "Start")
			p.SSH = ptr(ok && start == 2 && keyExists(`SYSTEM\CurrentControlSet\Services\sshd`))
			return nil
		},
	})
}

// bitlocker: os volumes que o BitLocker conhece (os internos). Sem o recurso (Windows sem o
// BitLocker instalado), o disco do sistema não está cifrado por ele.
func bitlocker(ctx context.Context, p *protocol.Posture) error {
	const ns = `root\cimv2\Security\MicrosoftVolumeEncryption`
	return wincom.Do(ctx, func() error {
		rows, err := wincom.QueryLoose(ns, "Win32_EncryptableVolume", []string{"DriveLetter", "ProtectionStatus", "ConversionStatus", "VolumeType"})
		if wincom.Missing(err) {
			p.Volumes = []protocol.PostureVolume{{Mount: systemDrive(), System: true, Encrypted: ptr(false), Detail: "sem o BitLocker instalado"}}
			return nil
		}
		if err != nil {
			return err
		}
		sys := systemDrive()
		for _, r := range rows {
			d := rowText(r["DriveLetter"])
			if d == "" || rowInt(r["VolumeType"]) == 2 { // sem letra (recuperação) ou removível
				continue
			}
			v := protocol.PostureVolume{Mount: d, System: strings.EqualFold(d, sys)}
			conv := rowInt(r["ConversionStatus"])
			switch rowInt(r["ProtectionStatus"]) {
			case 1:
				v.Encrypted, v.Detail = ptr(true), "BitLocker"
			case 0:
				v.Encrypted = ptr(false)
				switch conv {
				case 1:
					v.Detail = "BitLocker suspenso: cifrado, com a chave à vista"
				case 2:
					v.Detail = "cifrando agora"
				}
			default:
				v.Detail = "volume bloqueado"
			}
			p.Volumes = append(p.Volumes, v)
		}
		return nil
	})
}

func systemDrive() string {
	if d, err := windows.GetSystemWindowsDirectory(); err == nil && len(d) >= 2 {
		return d[:2]
	}
	return "C:"
}

// antivirus: a Central de Segurança (só o Windows de estação tem) e o estado do Defender.
func antivirus(ctx context.Context, p *protocol.Posture) error {
	return wincom.Do(ctx, func() error {
		rows, err := wincom.Query(`root\SecurityCenter2`, "SELECT displayName, productState FROM AntiVirusProduct", []string{"displayName", "productState"})
		switch {
		case err == nil:
			p.AVKnown = true
			for _, r := range rows {
				if n := rowText(r["displayName"]); n != "" {
					on, fresh := avState(rowInt(r["productState"]))
					p.Antivirus = append(p.Antivirus, protocol.PostureAV{Name: n, Active: &on, Updated: &fresh})
				}
			}
		case !wincom.Missing(err):
			return err
		}
		props := []string{"RealTimeProtectionEnabled", "AntivirusEnabled", "AntivirusSignatureAge"}
		def, err := wincom.Query(`root\Microsoft\Windows\Defender`, "SELECT "+strings.Join(props, ", ")+" FROM MSFT_MpComputerStatus", props)
		if err != nil || len(def) == 0 {
			return nil // sem o Defender (outro antivírus no lugar): a Central de Segurança já disse
		}
		rt, _ := def[0]["RealTimeProtectionEnabled"].(bool)
		on, _ := def[0]["AntivirusEnabled"].(bool)
		on = on && rt
		age := int(rowInt(def[0]["AntivirusSignatureAge"]))
		for i := range p.Antivirus {
			if strings.Contains(p.Antivirus[i].Name, "Defender") {
				if age >= 0 && age < 60000 {
					p.Antivirus[i].AgeDays = &age
				}
				return nil
			}
		}
		if on || !p.AVKnown { // no Windows Server não há Central de Segurança: vale o Defender
			av := protocol.PostureAV{Name: "Microsoft Defender", Active: &on}
			if age >= 0 && age < 60000 {
				av.AgeDays, av.Updated = &age, ptr(age <= 3)
			}
			p.Antivirus, p.AVKnown = append(p.Antivirus, av), true
		}
		return nil
	})
}

// localGroupMember é o LOCALGROUP_MEMBERS_INFO_2 da netapi32.
type localGroupMember struct {
	Sid   *windows.SID
	Usage uint32
	Name  *uint16
}

// userInfo20 é o USER_INFO_20.
type userInfo20 struct {
	Name, FullName, Comment *uint16
	Flags, UserID           uint32
}

const (
	ufAccountDisable = 0x2
	maxPreferred     = 0xFFFFFFFF
	filterNormal     = 0x2
)

// admins: os membros do grupo local de administradores (pelo SID: o nome do grupo muda com o
// idioma) e a situação das contas locais (desligada, convidado).
func admins(p *protocol.Posture) error {
	computer, _ := windows.ComputerName()
	local := map[uint32]userInfo20{}
	var buf *byte
	var n, total uint32
	if err := windows.NetUserEnum(nil, 20, filterNormal, &buf, maxPreferred, &n, &total, nil); err != nil {
		return fmt.Errorf("contas locais: %w", err)
	}
	for _, u := range unsafe.Slice((*userInfo20)(unsafe.Pointer(buf)), n) {
		local[u.UserID] = u
		if u.UserID == 501 {
			p.Guest = ptr(u.Flags&ufAccountDisable == 0)
		}
	}
	defer func() { _ = windows.NetApiBufferFree(buf) }()

	sid, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	group, _, _, err := sid.LookupAccount("")
	if err != nil {
		return fmt.Errorf("nome do grupo de administradores: %w", err)
	}
	g, err := windows.UTF16PtrFromString(group)
	if err != nil {
		return err
	}
	var mbuf *byte
	var read, all uint32
	r, _, _ := procNetLocalGroupGetMembers.Call(0, uintptr(unsafe.Pointer(g)), 2, uintptr(unsafe.Pointer(&mbuf)), maxPreferred,
		uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&all)), 0)
	if r != 0 {
		return fmt.Errorf("NetLocalGroupGetMembers: erro %d", r)
	}
	defer func() { _ = windows.NetApiBufferFree(mbuf) }()
	for _, m := range unsafe.Slice((*localGroupMember)(unsafe.Pointer(mbuf)), read) {
		a := protocol.PostureAdmin{Name: windows.UTF16PtrToString(m.Name)}
		if m.Sid != nil {
			a.SID = m.Sid.String()
		}
		if a.Name == "" {
			a.Name = a.SID // conta apagada: sobra o SID
		}
		a.Group = m.Usage == windows.SidTypeGroup || m.Usage == windows.SidTypeWellKnownGroup || m.Usage == windows.SidTypeAlias
		if dom, _, ok := strings.Cut(a.Name, `\`); ok && strings.EqualFold(dom, computer) && !a.Group {
			a.Local = true
			if c := m.Sid.SubAuthorityCount(); c > 0 {
				rid := m.Sid.SubAuthority(uint32(c) - 1)
				a.Builtin = rid == 500
				if u, ok := local[rid]; ok {
					a.Disabled = u.Flags&ufAccountDisable != 0
				}
			}
		}
		p.Admins = append(p.Admins, a)
	}
	p.AdminsKnown = true
	return nil
}
