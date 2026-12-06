/**
 * SCOACI — Espelho da base no Google Sheets (Apps Script vinculado à planilha "SCOACI - Espelho").
 *
 *  Site/banco ──► doPost (este script) ──► aba AUDIT (1ª aba) + uma aba por tabela do banco
 *  Planilha (edição de uma pessoa) ──► aoEditar ──► API do SCOACI ──► banco ──► site
 *
 * O servidor envia as alterações quando alguém usa o site (sem acessos extras ao banco). Nenhuma senha
 * ou sessão sai do banco. Abas editáveis: processos (caixa / linha nova), caixas, setores; aba "Entrada"
 * para pedidos de rearquivo/desarquivo. As demais são cópia somente leitura (edições são desfeitas).
 *
 * Instalação: ver integracoes/planilha/LEIAME.md.
 */

var PROPS = PropertiesService.getScriptProperties();
var ABA_ENTRADA = 'Entrada';
var ABA_AUDITORIA = 'AUDIT';
var CAB_ENTRADA = ['Tipo', 'Número', 'Ano', 'Caixa', 'Resultado', 'Registrado em'];

/* ------------------------------------------------------------------ menu ------------------------------------------------------------------ */

function onOpen() {
  SpreadsheetApp.getUi().createMenu('SCOACI')
    .addItem('1. Configurar', 'configurar')
    .addItem('2. Copiar tudo do sistema (ressincronizar)', 'ressincronizar')
    .addItem('Enviar alterações pendentes agora', 'sincronizarAgora')
    .addSeparator()
    .addItem('Ajuda', 'ajuda')
    .addToUi();
}

function configurar() {
  var ui = SpreadsheetApp.getUi();
  var ss = SpreadsheetApp.getActiveSpreadsheet();

  var url = pedir_(ui, 'Endereço do sistema', 'Ex.: https://scoaci.vercel.app', PROPS.getProperty('API_URL') || 'https://scoaci.vercel.app');
  if (url === null) return;
  var segredo = pedir_(ui, 'Segredo do espelho',
    'O mesmo valor da variável ESPELHO_SEGREDO na Vercel (24+ caracteres). Deixe em branco para manter o atual.', '');
  if (segredo === null) return;
  url = url.trim().replace(/\/+$/, '');
  if (!/^https:\/\//.test(url)) { ui.alert('O endereço precisa começar com https://'); return; }
  if (segredo) {
    if (segredo.length < 24) { ui.alert('O segredo precisa ter 24 caracteres ou mais.'); return; }
    PROPS.setProperty('SEGREDO', segredo);
  }
  if (!PROPS.getProperty('SEGREDO')) { ui.alert('Informe o segredo.'); return; }

  PROPS.setProperties({ API_URL: url, ID_ESPELHO: ss.getId() });

  // gatilho de edição (instalável: pode chamar a internet e sabe quem editou)
  var existe = ScriptApp.getProjectTriggers().some(function (t) { return t.getHandlerFunction() === 'aoEditar'; });
  if (!existe) ScriptApp.newTrigger('aoEditar').forSpreadsheet(ss).onEdit().create();

  prepararEntrada_(ss);

  ui.alert('SCOACI configurado',
    'Falta só publicar este script como App da Web (se ainda não fez):\n\n' +
    'Implantar → Nova implantação → Tipo: App da Web → Executar como: Eu → Quem pode acessar: Qualquer pessoa → Implantar.\n\n' +
    'Copie a URL do App da Web e coloque na Vercel como ESPELHO_URL (e ESPELHO_SEGREDO com o mesmo segredo), ' +
    'faça um Redeploy e depois use "Copiar tudo do sistema".',
    ui.ButtonSet.OK);
}

function ressincronizar() {
  var ui = SpreadsheetApp.getUi();
  if (ui.alert('Copiar tudo do sistema',
      'Todas as abas espelhadas serão apagadas e reescritas com os dados atuais do sistema (a aba Entrada não é tocada). Continuar?',
      ui.ButtonSet.YES_NO) !== ui.Button.YES) return;
  var r = api_('/interno/espelho/ressincronizar', {});
  if (!r.ok) { ui.alert('Erro: ' + r.message); return; }
  terminarEnvio_(ui, r.data);
}

function sincronizarAgora() {
  var ui = SpreadsheetApp.getUi();
  var r = api_('/interno/espelho/sincronizar', {});
  if (!r.ok) { ui.alert('Erro: ' + r.message); return; }
  terminarEnvio_(ui, r.data);
}

function terminarEnvio_(ui, d) {
  var limite = Date.now() + 4 * 60 * 1000;
  while (d && d.pendentes > 0 && Date.now() < limite) {
    var r = api_('/interno/espelho/sincronizar', {});
    if (!r.ok) { ui.alert('Erro: ' + r.message); return; }
    d = r.data;
  }
  if (d && d.pendentes > 0) ui.alert('Envio em andamento: faltam ' + d.pendentes + ' alterações. Clique em "Enviar alterações pendentes agora" em seguida.');
  else ui.alert('Planilha atualizada com o sistema.');
}

function ajuda() {
  SpreadsheetApp.getUi().alert('SCOACI — Espelho',
    '• As abas são cópia do sistema e se atualizam sozinhas quando alguém usa o site.\n' +
    '• Editáveis: processos (coluna caixa e linhas novas), caixas, setores.\n' +
    '  Linha nova: deixe a coluna pk em branco e preencha os campos; ao completar, o sistema grava e preenche o pk.\n' +
    '• Aba Entrada: Tipo (rearquivo/desarquivo), Número, Ano e Caixa → vira pedido no site.\n' +
    '• Outras abas são somente leitura: alterações são desfeitas automaticamente.\n' +
    '• Excluir linhas na planilha não apaga nada no sistema.\n' +
    '• A aba AUDIT registra todas as ações do sistema (com a lista de processos envolvidos); alterações feitas pela planilha aparecem lá com o seu e-mail.',
    SpreadsheetApp.getUi().ButtonSet.OK);
}

/* --------------------------------------------------------- servidor → planilha --------------------------------------------------------- */

function doGet() {
  return json_({ ok: true, servico: 'SCOACI espelho', configurado: !!PROPS.getProperty('SEGREDO') });
}

function doPost(e) {
  try {
    var lote = JSON.parse(e.postData.contents);
    var segredo = PROPS.getProperty('SEGREDO');
    if (!segredo || lote.segredo !== segredo) return json_({ ok: false, erro: 'segredo inválido' });
    var trava = LockService.getScriptLock();
    trava.waitLock(60000);
    try {
      aplicarLote_(lote);
    } finally {
      trava.releaseLock();
    }
    return json_({ ok: true });
  } catch (err) {
    return json_({ ok: false, erro: String(err && err.message || err) });
  }
}

function aplicarLote_(lote) {
  var porAba = {}, ordem = [];
  (lote.itens || []).forEach(function (it) {
    if (!porAba[it.aba]) { porAba[it.aba] = []; ordem.push(it.aba); }
    porAba[it.aba].push(it);
  });
  var ss = SpreadsheetApp.openById(PROPS.getProperty('ID_ESPELHO'));
  ordem.forEach(function (aba) {
    var def = lote.abas[aba];
    if (!def) return;
    var auditoria = def.planilha === 'auditoria';
    var sh = abaPreparada_(ss, auditoria ? ABA_AUDITORIA : aba, def);
    PROPS.setProperty('colunas:' + sh.getName(), JSON.stringify(def.colunas));
    if (auditoria) {
      if (sh.getIndex() !== 1) { ss.setActiveSheet(sh); ss.moveActiveSheet(1); }
      anexarAuditoria_(sh, def.colunas.length, porAba[aba]);
    } else {
      aplicarItens_(sh, def.colunas.length, porAba[aba]);
    }
  });
}

/** AUDIT só cresce: acrescenta as linhas novas no fim (sem reescrever a aba), ignorando as que já existem. */
function anexarAuditoria_(sh, ncol, itens) {
  var ultima = sh.getLastRow();
  var existentes = {};
  if (ultima > 1) sh.getRange(2, 1, ultima - 1, 1).getValues().forEach(function (l) { existentes[String(l[0])] = true; });
  var novas = [];
  itens.forEach(function (it) {
    if (it.op === 'T') {
      if (sh.getLastRow() > 1) sh.getRange(2, 1, sh.getLastRow() - 1, ncol).clearContent();
      existentes = {}; novas = []; ultima = 1;
      return;
    }
    if (it.op === 'D' || existentes[it.pk]) return;
    var linha = [String(it.pk)].concat((it.valores || []).map(seguro_));
    while (linha.length < ncol) linha.push('');
    existentes[it.pk] = true;
    novas.push(linha);
  });
  if (!novas.length) return;
  if (sh.getMaxRows() < ultima + novas.length) sh.insertRowsAfter(sh.getMaxRows(), ultima + novas.length - sh.getMaxRows());
  sh.getRange(ultima + 1, 1, novas.length, ncol).setNumberFormat('@').setValues(novas).setWrap(false);
}

function abaPreparada_(ss, nome, def) {
  var sh = ss.getSheetByName(nome) || ss.insertSheet(nome);
  var n = def.rotulos.length;
  var cab = sh.getRange(1, 1, 1, n);
  var atual = cab.getValues()[0].map(String);
  if (atual.join('\u0001') !== def.rotulos.join('\u0001')) {
    cab.setValues([def.rotulos]).setFontWeight('bold').setBackground('#0b1a33').setFontColor('#ffffff');
    sh.setFrozenRows(1);
    if (sh.getMaxColumns() > n) sh.getRange(1, n + 1, 1, sh.getMaxColumns() - n).clearContent();
    sh.getRange(1, 1, sh.getMaxRows(), n).setNumberFormat('@'); // texto como veio do sistema (sem conversões)
    sh.hideColumns(1); // pk: chave técnica
  }
  return sh;
}

function aplicarItens_(sh, ncol, itens) {
  var ultima = sh.getLastRow();
  // Caminho rápido: lote só com linhas novas (ex.: cópia inicial em vários lotes) → acrescenta no fim,
  // sem ler nem reescrever a aba inteira.
  var pks = ultima > 1 ? sh.getRange(2, 1, ultima - 1, 1).getValues() : [];
  var conhecidos = {};
  pks.forEach(function (l) { if (l[0] !== '') conhecidos[String(l[0])] = true; });
  if (itens.length && itens[0].op === 'T') {
    if (ultima > 1) sh.getRange(2, 1, ultima - 1, ncol).clearContent().clearNote();
    var resto = itens.slice(1);
    if (!resto.some(function (it) { return it.op === 'T'; })) {
      if (resto.length) aplicarItens_(sh, ncol, resto);
      return;
    }
    ultima = 1; pks = []; conhecidos = {};
  }
  var soNovas = itens.every(function (it) { return (it.op === 'I' || it.op === 'U') && !conhecidos[it.pk]; });
  if (soNovas) {
    var novas = itens.map(function (it) {
      var l = [String(it.pk)].concat((it.valores || []).map(seguro_));
      while (l.length < ncol) l.push('');
      return l;
    });
    if (sh.getMaxRows() < ultima + novas.length) sh.insertRowsAfter(sh.getMaxRows(), ultima + novas.length - sh.getMaxRows());
    sh.getRange(ultima + 1, 1, novas.length, ncol).setNumberFormat('@').setValues(novas);
    return;
  }
  var dados = ultima > 1 ? sh.getRange(2, 1, ultima - 1, ncol).getValues() : [];
  var indice = {};
  dados.forEach(function (l, i) { if (l[0] !== '') indice[String(l[0])] = i; });

  itens.forEach(function (it) {
    if (it.op === 'T') { dados = []; indice = {}; return; }
    var i = indice[it.pk];
    if (it.op === 'D') {
      if (i !== undefined) { dados[i] = null; delete indice[it.pk]; }
      return;
    }
    var linha = [String(it.pk)].concat((it.valores || []).map(seguro_));
    while (linha.length < ncol) linha.push('');
    if (i !== undefined) dados[i] = linha;
    else { indice[it.pk] = dados.length; dados.push(linha); }
  });

  dados = dados.filter(function (l) { return l !== null; });
  if (ultima > 1) sh.getRange(2, 1, ultima - 1, Math.max(ncol, 1)).clearContent().clearNote();
  if (dados.length) {
    if (sh.getMaxRows() < dados.length + 1) sh.insertRowsAfter(sh.getMaxRows(), dados.length + 1 - sh.getMaxRows());
    var faixa = sh.getRange(2, 1, dados.length, ncol);
    faixa.setNumberFormat('@');
    faixa.setValues(dados);
  }
}

/** Evita que um texto vindo do sistema vire fórmula na planilha. */
function seguro_(v) {
  if (typeof v === 'string' && /^[=+\-@]/.test(v)) return "'" + v;
  return v;
}

/* --------------------------------------------------------- planilha → servidor --------------------------------------------------------- */

function aoEditar(e) {
  if (!e || !e.range) return;
  var sh = e.range.getSheet();
  var nome = sh.getName();
  if (e.range.getRow() === 1) return;
  if (nome === ABA_ENTRADA) return processarEntrada_(e);
  var colunas = JSON.parse(PROPS.getProperty('colunas:' + nome) || 'null');
  if (!colunas || sh.getParent().getId() !== PROPS.getProperty('ID_ESPELHO')) return;

  var autor = autor_(e);
  var trava = LockService.getScriptLock();
  trava.waitLock(30000);
  try {
    var r0 = e.range.getRow(), nl = Math.min(e.range.getNumRows(), 50);
    var c0 = e.range.getColumn(), c1 = Math.min(e.range.getLastColumn(), colunas.length);
    for (var r = r0; r < r0 + nl; r++) {
      var linha = sh.getRange(r, 1, 1, colunas.length).getValues()[0];
      var pk = String(linha[0] || '').trim();
      var valores = {};
      if (!pk) {
        if (linha.slice(1).every(function (v) { return v === ''; })) continue; // linha apagada
        for (var k = 1; k < colunas.length; k++) if (linha[k] !== '') valores[colunas[k]] = String(linha[k]);
      } else {
        if (c0 === 1) { desfazer_(e, sh, r, 'A chave (pk) não pode ser alterada.'); continue; }
        for (var c = c0; c <= c1; c++) valores[colunas[c - 1]] = String(linha[c - 1]);
      }
      var resp = api_('/interno/espelho/editar', { aba: nome, pk: pk, valores: valores, autor: autor });
      if (resp.ok) {
        var nova = [String(resp.data.pk)].concat(resp.data.valores.map(seguro_));
        var faixa = sh.getRange(r, 1, 1, nova.length);
        faixa.setNumberFormat('@').setValues([nova]);
        faixa.clearNote();
      } else if (!pk) {
        sh.getRange(r, 2).setNote('⚠ Ainda não gravado: ' + resp.message);
      } else {
        desfazer_(e, sh, r, resp.message);
      }
    }
  } finally {
    trava.releaseLock();
  }
}

/** Desfaz a edição de uma célula (com o valor anterior) e explica o motivo numa nota. */
function desfazer_(e, sh, linha, motivo) {
  var unica = e.range.getNumRows() === 1 && e.range.getNumColumns() === 1;
  var cel = unica ? e.range : sh.getRange(linha, e.range.getColumn());
  if (unica) cel.setValue(e.oldValue === undefined ? '' : e.oldValue);
  cel.setNote('⚠ Não gravado: ' + motivo + (unica ? '' : '\nUse SCOACI → Copiar tudo do sistema para restaurar.'));
}

function processarEntrada_(e) {
  var sh = e.range.getSheet();
  var autor = autor_(e);
  var r0 = e.range.getRow(), nl = Math.min(e.range.getNumRows(), 100);
  var linhas = sh.getRange(r0, 1, nl, CAB_ENTRADA.length).getValues();
  linhas.forEach(function (l, i) {
    var tipo = String(l[0]).trim(), numero = String(l[1]).trim(), ano = String(l[2]).trim(), caixa = String(l[3]).trim();
    if (!tipo || !numero || !ano || String(l[4]).trim()) return; // incompleta ou já processada
    var resp = api_('/interno/espelho/entrada', { tipo: tipo, numero: numero, ano: ano, caixa: caixa, autor: autor });
    var res = sh.getRange(r0 + i, 5, 1, 2);
    if (resp.ok) res.setValues([['✔ ' + (resp.message || 'Registrado'), new Date()]]).setFontColor('#0a7a3d');
    else res.setValues([['⚠ ' + resp.message + ' (apague esta célula para tentar de novo)', '']]).setFontColor('#b3261e');
  });
}

function prepararEntrada_(ss) {
  var sh = ss.getSheetByName(ABA_ENTRADA) || ss.insertSheet(ABA_ENTRADA);
  sh.getRange(1, 1, 1, CAB_ENTRADA.length).setValues([CAB_ENTRADA]).setFontWeight('bold').setBackground('#d4af37');
  sh.setFrozenRows(1);
  var regra = SpreadsheetApp.newDataValidation().requireValueInList(['rearquivo', 'desarquivo'], true).setAllowInvalid(false).build();
  sh.getRange(2, 1, sh.getMaxRows() - 1, 1).setDataValidation(regra);
  sh.getRange(2, 2, sh.getMaxRows() - 1, 3).setNumberFormat('0');
}

/* ---------------------------------------------------------------- apoio ---------------------------------------------------------------- */

function api_(caminho, corpo) {
  var url = PROPS.getProperty('API_URL'), segredo = PROPS.getProperty('SEGREDO');
  if (!url || !segredo) return { ok: false, message: 'Planilha não configurada (menu SCOACI → Configurar).' };
  try {
    var resp = UrlFetchApp.fetch(url + caminho, {
      method: 'post', contentType: 'application/json', muteHttpExceptions: true,
      headers: { 'X-Espelho-Segredo': segredo }, payload: JSON.stringify(corpo)
    });
    var env = JSON.parse(resp.getContentText() || '{}');
    if (typeof env.ok !== 'boolean') return { ok: false, message: 'resposta inesperada (HTTP ' + resp.getResponseCode() + ')' };
    return env;
  } catch (err) {
    return { ok: false, message: 'sistema indisponível: ' + (err && err.message || err) };
  }
}

function autor_(e) {
  try {
    var email = (e && e.user && e.user.getEmail && e.user.getEmail()) || Session.getActiveUser().getEmail();
    return email || '';
  } catch (err) {
    return '';
  }
}

function pedir_(ui, titulo, texto, padrao) {
  var r = ui.prompt(titulo, texto + (padrao ? '\n\nAtual: ' + padrao : ''), ui.ButtonSet.OK_CANCEL);
  if (r.getSelectedButton() !== ui.Button.OK) return null;
  var v = r.getResponseText().trim();
  return v === '' ? padrao : v;
}

function json_(o) {
  return ContentService.createTextOutput(JSON.stringify(o)).setMimeType(ContentService.MimeType.JSON);
}
