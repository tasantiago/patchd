package errcode

import "golang.org/x/sys/windows"

// messageFiles: as mensagens que não estão na lista geral do Windows moram nestes arquivos dele.
var messageFiles = []struct {
	from, to uint32
	file     string
}{{600, 999, "mprmsg.dll"}, {2100, 2999, "netmsg.dll"}, {12000, 12999, "wininet.dll"}, {0x80072ee0, 0x80072fff, "wininet.dll"}, {0xc0000000, 0xc0ffffff, "ntdll.dll"}}

// System é o que o próprio Windows diz deste código, na língua dele; vazio: ele também não sabe.
func System(v uint32) string {
	if s := message(windows.FORMAT_MESSAGE_FROM_SYSTEM, 0, v); s != "" {
		return s
	}
	for _, f := range messageFiles {
		if v < f.from || v > f.to {
			continue
		}
		h, err := windows.LoadLibraryEx(f.file, 0, windows.LOAD_LIBRARY_AS_DATAFILE|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
		if err != nil {
			continue
		}
		id := v
		if v>>16 == 0x8007 {
			id = v & 0xffff
		}
		s := message(windows.FORMAT_MESSAGE_FROM_HMODULE, uintptr(h), id)
		_ = windows.FreeLibrary(h)
		if s != "" {
			return s
		}
	}
	return ""
}

func message(from uint32, source uintptr, id uint32) string {
	buf := make([]uint16, 1024)
	n, err := windows.FormatMessage(from|windows.FORMAT_MESSAGE_IGNORE_INSERTS, source, id, 0, buf, nil)
	if err != nil || n == 0 {
		return ""
	}
	return tidy(windows.UTF16ToString(buf[:n]))
}
