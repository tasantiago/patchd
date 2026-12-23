// Trocar a senha de uma conta local sem pôr a senha na linha de comando: o script vem pela entrada.
ObjC.import('OpenDirectory');
function nota(e) { return e.isNil() ? 'sem erro' : ObjC.unwrap(e.localizedDescription) + ' (' + e.code + ')'; }
const e1 = Ref(), e2 = Ref(), e3 = Ref(), e4 = Ref(), e5 = Ref();
const node = $.ODNode.nodeWithSessionTypeError($.ODSession.defaultSession, $.kODNodeTypeLocalNodes, e1);
const rec = node.recordWithRecordTypeNameAttributesError($.kODRecordTypeUsers, CONTA, null, e2);
let out = ['no=' + !node.isNil(), 'conta=' + !rec.isNil()];
out.push('antiga vale=' + rec.verifyPasswordError(ANTIGA, e3));
out.push('troca=' + rec.changePasswordToPasswordError(ANTIGA, NOVA, e4) + ' ' + nota(e4[0]));
out.push('nova vale=' + rec.verifyPasswordError(NOVA, e5));
out.join('; ');
