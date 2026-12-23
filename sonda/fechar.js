// Fechar um programa com educação (o NSRunningApplication não passa pela permissão de Automação).
ObjC.import('AppKit');
const apps = ObjC.unwrap($.NSWorkspace.sharedWorkspace.runningApplications);
const regular = apps.filter(a => a.activationPolicy == 0).map(a => ObjC.unwrap(a.bundleIdentifier) + ' ' + a.processIdentifier + ' ' + ObjC.unwrap(a.bundleURL.path));
const alvo = $.NSRunningApplication.runningApplicationsWithBundleIdentifier(ID);
const list = ObjC.unwrap(alvo);
'abertos: ' + regular.join(' | ') + '\nalvo: ' + list.length + '\nterminate: ' + list.map(a => a.terminate).join(',');
