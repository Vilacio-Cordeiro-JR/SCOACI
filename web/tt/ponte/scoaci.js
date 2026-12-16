'use strict';
/* Ponte SCOACI → Tabela de Temporalidade (carregada no <head>, antes dos scripts da tabela).
   - Aplica o tema do SCOACI (cookie sca_tema) antes da pintura e segue as trocas feitas na tela principal.
   - Marca o documento como "dentro do SCOACI" (esconde a barra própria da tabela).
   - Sessão expirada: o servidor responde 401 ao assistente; aqui avisamos a tela principal para voltar ao login. */
(function () {
    var raiz = document.documentElement;
    function lerCookie() {
        var m = document.cookie.match(/(?:^|;\s*)sca_tema=(claro|escuro)/);
        return m ? m[1] : 'claro';
    }
    function aplicar(t) { raiz.setAttribute('data-tema', t === 'escuro' ? 'escuro' : 'claro'); }
    aplicar(lerCookie());
    if (window.parent !== window) raiz.classList.add('no-scoaci');

    window.addEventListener('message', function (e) {
        if (e.origin !== location.origin || !e.data || e.data.tipo !== 'sca-tema') return;
        aplicar(e.data.tema);
    });

    // Fetch do assistente: se a sessão caiu, a tela principal cuida (volta ao login).
    var fetchOriginal = window.fetch;
    window.fetch = function (url, opts) {
        return fetchOriginal.apply(this, arguments).then(function (r) {
            if (r.status === 401 && String(url).indexOf('/app/temporalidade/') === 0 && window.parent !== window) {
                try { window.parent.postMessage({ tipo: 'sca-tt-sessao' }, location.origin); } catch (e) { /* sem tela principal */ }
            }
            return r;
        });
    };
})();
