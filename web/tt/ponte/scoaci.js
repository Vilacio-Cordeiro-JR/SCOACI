'use strict';
/* Ponte SCOACI → Tabela de Temporalidade (carregada no <head>, antes dos scripts da tabela).
   - Aplica o tema do SCOACI (cookie sca_tema) antes da pintura e segue as trocas feitas na tela principal.
   - Marca o documento como "dentro do SCOACI" (esconde a barra própria da tabela e o botão do assistente,
     que no SCOACI é o botão flutuante do canto).
   - ?agente=1: modo "só assistente", usado pelo painel do botão flutuante.
   - A conversa do assistente fica guardada neste aparelho (localStorage), não só na aba; o SCOACI apaga ao sair.
   - Sessão expirada: o servidor responde 401 ao assistente; aqui avisamos a tela principal para voltar ao login. */
(function () {
    var raiz = document.documentElement;
    var embutido = window.parent !== window;
    var soAgente = /[?&]agente=1\b/.test(location.search);
    var CHAVE_TT = 'agente_conversa', CHAVE_SCOACI = 'sca_tt_agente';

    function lerCookie() {
        var m = document.cookie.match(/(?:^|;\s*)sca_tema=(claro|escuro)/);
        return m ? m[1] : 'claro';
    }
    function aplicar(t) { raiz.setAttribute('data-tema', t === 'escuro' ? 'escuro' : 'claro'); }
    function avisarPai(msg) {
        if (!embutido) return;
        try { window.parent.postMessage(msg, location.origin); } catch (e) { /* sem tela principal */ }
    }
    aplicar(lerCookie());
    if (embutido) raiz.classList.add('no-scoaci');
    if (soAgente) raiz.classList.add('so-agente');

    window.addEventListener('message', function (e) {
        if (e.origin !== location.origin || !e.data) return;
        if (e.data.tipo === 'sca-tema') aplicar(e.data.tema);
        if (e.data.tipo === 'sca-agente-foco') { var i = document.getElementById('agenteInput'); if (i) i.focus(); }
    });

    // Conversa persistente: o agente.js da tabela usa sessionStorage; redirecionamos só a chave dele.
    try {
        var P = Storage.prototype, get = P.getItem, set = P.setItem, rem = P.removeItem;
        P.getItem = function (k) { return (this === window.sessionStorage && k === CHAVE_TT) ? get.call(window.localStorage, CHAVE_SCOACI) : get.call(this, k); };
        P.setItem = function (k, v) { return (this === window.sessionStorage && k === CHAVE_TT) ? set.call(window.localStorage, CHAVE_SCOACI, v) : set.call(this, k, v); };
        P.removeItem = function (k) { return (this === window.sessionStorage && k === CHAVE_TT) ? rem.call(window.localStorage, CHAVE_SCOACI) : rem.call(this, k); };
    } catch (e) { /* navegador sem storage: a conversa fica só em memória */ }

    // Fetch do assistente: se a sessão caiu, a tela principal cuida (volta ao login).
    var fetchOriginal = window.fetch;
    window.fetch = function (url) {
        return fetchOriginal.apply(this, arguments).then(function (r) {
            if (r.status === 401 && String(url).indexOf('/app/temporalidade/') === 0) avisarPai({ tipo: 'sca-tt-sessao' });
            return r;
        });
    };

    // Depois dos DOMContentLoaded da tabela (este script vem antes, no <head>; o painel é criado por eles).
    document.addEventListener('DOMContentLoaded', function () { setTimeout(ajustarPainel, 0); });
    function ajustarPainel() {
        var sub = document.querySelector('#agentePanel .agente__sub');
        if (sub) sub.textContent = 'Conversa guardada neste aparelho. "Nova conversa" apaga.';
        if (!soAgente) return;

        // Só assistente: abre o painel de uma vez; o × fecha o painel do SCOACI.
        var panel = document.getElementById('agentePanel');
        var btn = document.getElementById('btnAgente');
        if (panel && btn && panel.hidden) btn.click();
        document.addEventListener('keydown', function (e) {
            if (e.key === 'Escape' && !document.querySelector('dialog[open]')) avisarPai({ tipo: 'sca-agente-fechar' });
        });
        if (panel) panel.addEventListener('click', function (e) {
            if (e.target.closest('[data-ag-fechar]')) { e.stopImmediatePropagation(); avisarPai({ tipo: 'sca-agente-fechar' }); }
        }, true);

        // Assistente desligado no servidor: explica em vez de deixar um campo que só dá erro.
        fetchOriginal('/app/temporalidade/agente', { credentials: 'same-origin' })
            .then(function (r) { return r.ok ? r.json() : null; })
            .then(function (d) {
                if (d && d.ativo) return;
                var box = document.getElementById('agenteMsgs');
                if (!box) return;
                var aviso = document.createElement('div');
                aviso.className = 'ag-msg ag-msg--erro sca-agente-off';
                aviso.textContent = 'O assistente ainda não está ligado no servidor (falta configurar a chave LLM_API_KEY). A pesquisa da Tabela de Temporalidade continua funcionando.';
                box.prepend(aviso);
                var f = document.getElementById('agenteForm'); if (f) f.classList.add('sca-desligado');
            })
            .catch(function () { /* sem rede: o próprio painel mostra o erro ao enviar */ });
    }
})();
