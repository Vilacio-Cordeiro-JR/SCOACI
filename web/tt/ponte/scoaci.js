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
    window.fetch = function (url, opts) {
        var ehAgente = String(url).indexOf('/app/temporalidade/agente') === 0 && opts && opts.method === 'POST';
        return fetchOriginal.apply(this, arguments).then(function (r) {
            if (r.status === 401 && String(url).indexOf('/app/temporalidade/') === 0) avisarPai({ tipo: 'sca-tt-sessao' });
            if (ehAgente && r.ok) r.clone().json().then(Memoria.respostaRecebida).catch(function () { /* resposta sem JSON */ });
            return r;
        });
    };

    // Depois dos DOMContentLoaded da tabela (este script vem antes, no <head>; o painel é criado por eles).

    /* ------------------------------------------------------------------------------------------------
       Memória do assistente: botões Certo / Errado em cada resposta que traz tipologia.
       Marcar não chama a IA (vai para /app/temporalidade/feedback e fica PENDENTE para o arquivista).
       Só "Não sei a correta — perguntar ao assistente" faz uma nova pergunta à IA; a resposta dela, se
       confirmada, vira a correção da sugestão anterior.
       ------------------------------------------------------------------------------------------------ */
    var CHAVE_META = 'sca_tt_agente_meta';
    var Memoria = {
        meta: null,
        ler: function () {
            if (this.meta) return this.meta;
            var m = null;
            try { m = JSON.parse(localStorage.getItem(CHAVE_META) || 'null'); } catch (e) { m = null; }
            this.meta = (m && typeof m === 'object') ? m : {};
            this.meta.respostas = this.meta.respostas || {};
            this.meta.fb = this.meta.fb || {};
            return this.meta;
        },
        gravar: function () {
            var m = this.ler();
            // guarda só as 60 respostas mais recentes
            ['respostas', 'fb'].forEach(function (k) {
                var ch = Object.keys(m[k]);
                if (ch.length > 60) ch.slice(0, ch.length - 60).forEach(function (c) { delete m[k][c]; });
            });
            try { localStorage.setItem(CHAVE_META, JSON.stringify(m)); } catch (e) { /* sem storage */ }
        },
        limpar: function () { this.meta = { respostas: {}, fb: {} }; try { localStorage.removeItem(CHAVE_META); } catch (e) { /* nada */ } },
        hash: function (s) {
            var h = 5381; s = String(s || '');
            for (var i = 0; i < s.length; i++) h = ((h << 5) + h + s.charCodeAt(i)) | 0;
            return 'h' + (h >>> 0).toString(36) + s.length;
        },
        conversa: function () {
            try { var c = JSON.parse(localStorage.getItem(CHAVE_SCOACI) || '[]'); return Array.isArray(c) ? c : []; } catch (e) { return []; }
        },
        respostaRecebida: function (d) {
            if (!d || typeof d.texto !== 'string') return;
            var m = Memoria.ler();
            m.respostas[Memoria.hash(d.texto)] = { casos: Array.isArray(d.casos) ? d.casos : [], seguimento: m.pendente || null };
            m.pendente = null;
            Memoria.gravar();
            setTimeout(function () { Memoria.decorar(); }, 0);
        },
        iniciar: function () {
            var box = document.getElementById('agenteMsgs');
            if (!box) return;
            var self = this;
            new MutationObserver(function () { self.decorar(); }).observe(box, { childList: true });
            box.addEventListener('click', function (e) { self.clique(e); });
            box.addEventListener('input', function (e) {
                if (e.target.matches('[data-fb-cod]')) self.previaCodigo(e.target);
            });
            var painel = document.getElementById('agentePanel');
            if (painel) painel.addEventListener('click', function (e) {
                if (e.target.closest('[data-ag-nova]')) self.limpar();
            }, true);
            this.decorar();
        },
        // Descrição do documento: a pergunta que levou à resposta (se for curta, junto com a anterior).
        descricao: function (conv, idx) {
            var us = [];
            for (var i = idx - 1; i >= 0 && us.length < 2; i--) if (conv[i].role === 'user') us.unshift(conv[i].content);
            if (!us.length) return '';
            var ult = us[us.length - 1];
            if (us.length > 1 && ult.split(/\s+/).filter(Boolean).length <= 4) return us[0] + ' ' + ult;
            return ult;
        },
        itens: function () {
            var box = document.getElementById('agenteMsgs'); if (!box) return [];
            var bots = box.querySelectorAll('.ag-msg--bot:not(.ag-msg--wait)');
            var conv = this.conversa(), resp = [];
            conv.forEach(function (m, i) { if (m.role === 'assistant') resp.push(i); });
            if (bots.length !== resp.length) return [];
            var self = this, out = [];
            Array.prototype.forEach.call(bots, function (el, k) {
                var i = resp[k], vistos = {}, cods = [];
                el.querySelectorAll('button.ag-cod[data-gloss]').forEach(function (b) {
                    var c = b.getAttribute('data-gloss');
                    if (!vistos[c]) { vistos[c] = 1; cods.push({ cod: c, tipologia: b.getAttribute('title') || '' }); }
                });
                var h = self.hash(conv[i].content);
                out.push({ el: el, h: h, k: i + ':' + h, cods: cods, descricao: self.descricao(conv, i) });
            });
            return out;
        },
        decorar: function () {
            var self = this, m = this.ler();
            this.itens().forEach(function (it) {
                var info = m.respostas[it.h] || {};
                if (info.casos && info.casos.length && !it.el.querySelector('.sca-fb-base')) {
                    var p = document.createElement('p');
                    p.className = 'sca-fb-base';
                    p.textContent = 'Baseado em caso semelhante validado pelo arquivista (' + info.casos.map(function (c) { return '#' + c.id; }).join(', ') + ').';
                    it.el.appendChild(p);
                }
                if (!it.cods.length) return;
                var bloco = it.el.querySelector('.sca-fb');
                if (!bloco) { bloco = document.createElement('div'); bloco.className = 'sca-fb'; it.el.appendChild(bloco); }
                bloco.setAttribute('data-fb-k', it.k);
                var novo = self.html(it, m.fb[it.k] || {}, info);
                if (bloco._html !== novo) { bloco.innerHTML = novo; bloco._html = novo; } // não apaga o que está sendo digitado
            });
        },
        esc: function (s) { return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]; }); },
        html: function (it, st, info) {
            var e = this.esc;
            if (st.fim) return '<p class="sca-fb-msg sca-fb-msg--' + e(st.acao || 'ok') + '">' + e(st.fim) + '</p>';
            if (st.passo === 'perguntou') return '<p class="sca-fb-msg">Perguntei ao assistente. Marque a próxima resposta como Certo se ela trouxer a tipologia correta.</p>';
            var seg = info.seguimento;
            if (st.passo === 'qualCerta') {
                return '<p class="sca-fb-tit">Qual tipologia está certa?</p><div class="sca-fb-ops">' + it.cods.map(function (c) {
                    return '<button type="button" class="sca-fb-chip" data-fb-certo="' + e(c.cod) + '"><b>' + e(c.cod) + '</b> ' + e(c.tipologia) + '</button>';
                }).join('') + '</div><button type="button" class="sca-fb-link" data-fb-voltar>Voltar</button>';
            }
            if (st.passo === 'errado') {
                var sel = it.cods.length > 1
                    ? '<label class="sca-fb-lbl">Qual sugestão estava errada?<select data-fb-errada>' + it.cods.map(function (c) { return '<option value="' + e(c.cod) + '">' + e(c.cod + ' ' + c.tipologia) + '</option>'; }).join('') + '</select></label>'
                    : '';
                return '<p class="sca-fb-tit">O que errou?</p>' + sel +
                    '<label class="sca-fb-lbl">Tipologia correta (código)<input type="text" inputmode="numeric" maxlength="13" placeholder="000.00.00.000" data-fb-cod></label>' +
                    '<p class="sca-fb-previa" data-fb-previa></p>' +
                    '<label class="sca-fb-lbl">Por quê?<textarea rows="2" maxlength="600" data-fb-motivo placeholder="Ex.: é cópia, o original fica no RH"></textarea></label>' +
                    '<p class="sca-fb-erro" data-fb-erro></p>' +
                    '<div class="sca-fb-ops"><button type="button" class="sca-fb-btn sca-fb-btn--ok" data-fb-enviar-correcao>Enviar correção</button>' +
                    '<button type="button" class="sca-fb-btn" data-fb-perguntar>Não sei a correta: perguntar ao assistente</button>' +
                    '<button type="button" class="sca-fb-link" data-fb-voltar>Cancelar</button></div>';
            }
            var titulo = seg ? 'Esta resposta trouxe a tipologia correta?' : 'A tipologia sugerida está certa?';
            return '<p class="sca-fb-tit">' + titulo + '</p><div class="sca-fb-ops">' +
                '<button type="button" class="sca-fb-btn sca-fb-btn--ok" data-fb-certo-ini>✓ Certo</button>' +
                '<button type="button" class="sca-fb-btn sca-fb-btn--nao" data-fb-errado-ini>✗ Errado</button></div>' +
                (st.erro ? '<p class="sca-fb-erro">' + this.esc(st.erro) + '</p>' : '');
        },
        estado: function (h, novo) {
            var m = this.ler();
            m.fb[h] = novo; this.gravar(); this.decorar();
        },
        item: function (k) { var x = this.itens().filter(function (it) { return it.k === k; }); return x[0]; },
        previaCodigo: function (inp) {
            var bloco = inp.closest('.sca-fb'), out = bloco && bloco.querySelector('[data-fb-previa]');
            if (!out) return;
            var v = inp.value.trim(), d = (/^\d{3}\.\d{2}\.\d{2}\.\d{3}$/.test(v) && typeof docByCod === 'function') ? docByCod(v) : null;
            out.textContent = !v ? '' : (d ? d.descricao : (/^\d{3}\.\d{2}\.\d{2}\.\d{3}$/.test(v) ? 'Código não existe na tabela.' : 'Formato: 000.00.00.000'));
            out.className = 'sca-fb-previa' + (d ? ' ok' : '');
        },
        enviar: function (it, corpo) {
            var self = this, m = this.ler(), info = m.respostas[it.h] || {}, h = it.k;
            corpo.casos_usados = (info.casos || []).map(function (c) { return c.id; });
            this.estado(h, { passo: 'enviando', fim: 'Enviando…', acao: 'ok' });
            fetchOriginal('/app/temporalidade/feedback', {
                method: 'POST', credentials: 'same-origin',
                headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(corpo)
            }).then(function (r) {
                if (r.status === 401) avisarPai({ tipo: 'sca-tt-sessao' });
                return r.json().catch(function () { return {}; }).then(function (d) { return { ok: r.ok, d: d }; });
            }).then(function (x) {
                if (!x.ok) return self.estado(h, { erro: (x.d && x.d.erro) || 'Não foi possível registrar agora.' });
                self.estado(h, { fim: x.d.mensagem || 'Registrado.', acao: x.d.acao || 'pendente' });
            }).catch(function () { self.estado(h, { erro: 'Sem conexão. Tente de novo.' }); });
        },
        certo: function (it, cod) {
            var c = it.cods.filter(function (x) { return x.cod === cod; })[0]; if (!c) return;
            var seg = (this.ler().respostas[it.h] || {}).seguimento;
            if (seg) {
                // Resposta ao "perguntar ao assistente": confirma a correção da sugestão anterior.
                if (c.cod === seg.cod_sugerido) return this.estado(it.k, { erro: 'É a mesma tipologia que estava errada.' });
                return this.enviar(it, { descricao: seg.descricao, cod_sugerido: seg.cod_sugerido, tipologia_sugerida: seg.tipologia_sugerida, resultado: 'errado', cod_correto: c.cod, motivo: seg.motivo });
            }
            this.enviar(it, { descricao: it.descricao, cod_sugerido: c.cod, tipologia_sugerida: c.tipologia, resultado: 'certo', ambigua: it.cods.length > 1 });
        },
        clique: function (e) {
            var bloco = e.target.closest('.sca-fb'); if (!bloco) return;
            var h = bloco.getAttribute('data-fb-k'), it = this.item(h); if (!it) return;
            var b;
            if (e.target.closest('[data-fb-certo-ini]')) {
                return it.cods.length > 1 ? this.estado(h, { passo: 'qualCerta' }) : this.certo(it, it.cods[0].cod);
            }
            if ((b = e.target.closest('[data-fb-certo]'))) return this.certo(it, b.getAttribute('data-fb-certo'));
            if (e.target.closest('[data-fb-errado-ini]')) return this.estado(h, { passo: 'errado' });
            if (e.target.closest('[data-fb-voltar]')) return this.estado(h, {});
            var enviarCorr = e.target.closest('[data-fb-enviar-correcao]'), perguntar = e.target.closest('[data-fb-perguntar]');
            if (!enviarCorr && !perguntar) return;
            var selErr = bloco.querySelector('[data-fb-errada]');
            var codErr = selErr ? selErr.value : it.cods[0].cod;
            var errada = it.cods.filter(function (x) { return x.cod === codErr; })[0] || it.cods[0];
            var motivo = (bloco.querySelector('[data-fb-motivo]').value || '').trim();
            var codOk = (bloco.querySelector('[data-fb-cod]').value || '').trim();
            var avisar = function (msg) { var p = bloco.querySelector('[data-fb-erro]'); if (p) p.textContent = msg; };
            if (!motivo) return avisar('Conte por que a sugestão estava errada.');
            var seg = (this.ler().respostas[it.h] || {}).seguimento;
            var base = seg || { descricao: it.descricao, cod_sugerido: errada.cod, tipologia_sugerida: errada.tipologia };
            if (enviarCorr) {
                var d = typeof docByCod === 'function' ? docByCod(codOk) : null;
                if (!d) return avisar('Informe um código da tabela no formato 000.00.00.000.');
                if (codOk === base.cod_sugerido) return avisar('É a mesma tipologia que estava errada.');
                return this.enviar(it, { descricao: base.descricao, cod_sugerido: base.cod_sugerido, tipologia_sugerida: base.tipologia_sugerida, resultado: 'errado', cod_correto: codOk, motivo: motivo });
            }
            // Perguntar ao assistente (única ação daqui que chama a IA).
            var m = this.ler();
            m.pendente = { descricao: base.descricao, cod_sugerido: base.cod_sugerido, tipologia_sugerida: base.tipologia_sugerida, motivo: motivo };
            m.fb[h] = { passo: 'perguntou' };
            this.gravar();
            var input = document.getElementById('agenteInput'), form = document.getElementById('agenteForm');
            if (input && form) {
                input.value = 'A sugestão ' + base.cod_sugerido + ' (' + base.tipologia_sugerida + ') não serve: ' + motivo + '. Qual seria a tipologia correta?';
                form.requestSubmit();
            }
            this.decorar();
        }
    };

    document.addEventListener('DOMContentLoaded', function () { setTimeout(function () { ajustarPainel(); Memoria.iniciar(); }, 0); });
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
