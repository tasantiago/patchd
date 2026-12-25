package api

// LinuxInstallScripts: os scripts do instalador, para os testes os rodarem.
func LinuxInstallScripts(server, relay string, ca, wait bool) (install, remove string) {
	return linuxInstallScript(server, relay, ca, wait), linuxRemoveScript
}
