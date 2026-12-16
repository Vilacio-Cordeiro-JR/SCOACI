'use strict';

/* ==========================================================================
   Assistente de classificação (chat + ajuda na pesquisa)
   --------------------------------------------------------------------------
   - A busca local (search.js) escolhe as tipologias candidatas; só elas vão
     para o modelo, pela função /api/agente (a chave fica no servidor).
   - A conversa fica só nesta aba (sessionStorage) e some ao fechá-la.
   - Todo código citado pelo modelo é conferido na tabela antes de aparecer.
   Usa do app.js: allDocs, pathTo, docByCod, handleSearch, setSearchFilters.
   ========================================================================== */

(function () {
    const API = '/app/temporalidade/agente';
    const KEY = 'agente_conversa';
    const MAX_CAND = 14;
    const MAX_MSG = 1000;
    const COD_RE = /\b\d{3}\.\d{2}\.\d{2}\.\d{3}\b/g;

    const T = window.TTDSearch;
    const esc = T.esc;

    let ativo = false;
    let ocupado = false;
    let conversa = lerConversa();
    let sugestao = null; // { consulta, estado: 'carregando'|'ok'|'erro', dados|erro }

    /* ---------- Candidatas ---------- */

    function destTexto(d) {
        if (d.eliminacao === true) return 'Eliminação';
        if (d.eliminacao === false) return 'Guarda permanente';
        return 'conforme observação';
    }

    function linhaCandidata(doc) {
        const d = doc.documento || {};
        const p = pathTo(doc);
        const fn = p[2] ? `${p[2].cod} ${p[2].descricao.toLowerCase()}` : '';
        const caminho = [fn, p[3] && p[3].descricao, p[4] && p[4].descricao].filter(Boolean).join(' > ');
        const obs = String(d.obs || '').replace(/\s+/g, ' ').slice(0, 180);
        return [doc.cod, doc.descricao, d.prazo_vigencia ?? '', d.unidade_atribuicao_arquivistica ?? '', destTexto(d), obs || '-', caminho].join(' | ');
    }

    function buscar(texto) {
        const idx = window.TTDSearch.engine.index;
        if (!idx || !String(texto || '').trim()) return [];
        return T.search(idx, texto).results.map((r) => r.doc);
    }

    function recuperar(texto, max = MAX_CAND) {
        const idx = window.TTDSearch.engine.index;
        return idx ? T.retrieve(idx, texto, max) : [];
    }

    // Pergunta curta depois de outra ("e se for cópia?"): junta a anterior
    // para o modelo ainda ver as tipologias do documento de que se fala.
    function candidatas(pergunta) {
        const anterior = conversa.filter((m) => m.role === 'user').slice(-1).map((m) => m.content)[0];
        const curta = T.parseQuery(pergunta).terms.filter((t) => !t.stop).length <= 4;
        let docs = recuperar(pergunta);
        if (anterior && curta) {
            const contexto = recuperar(`${anterior} ${pergunta}`, 8);
            docs = [...contexto, ...docs.filter((d) => !contexto.includes(d))];
        }
        return docs.slice(0, MAX_CAND).map(linhaCandidata);
    }

    /* ---------- Rede ---------- */

    async function chamar(corpo) {
        const r = await fetch(API, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(corpo)
        });
        let data = null;
        try { data = await r.json(); } catch (e) { data = null; }
        if (!r.ok) throw new Error((data && data.erro) || 'O assistente não respondeu agora.');
        return data;
    }

    function verificar() {
        if (typeof fetch !== 'function') return;
        fetch(API, { method: 'GET' })
            .then((r) => (r.ok ? r.json() : null))
            .then((d) => {
                ativo = !!(d && d.ativo);
                const btn = document.getElementById('btnAgente');
                if (btn) btn.hidden = !ativo;
                if (ativo && typeof renderSearchResults === 'function' && searchTerms.length) renderSearchResults();
            })
            .catch(() => { ativo = false; });
    }

    /* ---------- Conversa (só nesta aba) ---------- */

    function lerConversa() {
        try {
            const c = JSON.parse(sessionStorage.getItem(KEY) || '[]');
            return Array.isArray(c) ? c.filter((m) => m && typeof m.content === 'string') : [];
        } catch (e) { return []; }
    }

    function salvarConversa() {
        try { sessionStorage.setItem(KEY, JSON.stringify(conversa)); } catch (e) { /* aba sem storage: fica só em memória */ }
    }

    function novaConversa() {
        conversa = [];
        try { sessionStorage.removeItem(KEY); } catch (e) { /* nada */ }
        renderChat();
        document.getElementById('agenteInput').focus();
    }

    /* ---------- Texto da resposta ---------- */

    // Markdown mínimo (negrito, listas, parágrafos) e códigos conferidos na tabela.
    function formatar(texto) {
        const invalidos = new Set();
        const linha = (s) => esc(s)
            .replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
            .replace(COD_RE, (cod) => {
                const doc = docByCod(cod);
                if (!doc) { invalidos.add(cod); return `<s class="ag-cod ag-cod--bad" title="Código não existe na tabela">${cod}</s>`; }
                return `<button type="button" class="ag-cod" data-gloss="${cod}" title="${esc(doc.descricao)}">${cod}</button>`;
            });
        let html = '';
        let lista = false;
        String(texto).split(/\n/).forEach((raw) => {
            const l = raw.trim();
            const item = l.match(/^(?:[-*•]|\d+[.)])\s+(.*)$/);
            if (item) {
                if (!lista) { html += '<ul>'; lista = true; }
                html += `<li>${linha(item[1])}</li>`;
                return;
            }
            if (lista) { html += '</ul>'; lista = false; }
            if (l) html += `<p>${linha(l.replace(/^#+\s*/, ''))}</p>`;
        });
        if (lista) html += '</ul>';
        if (invalidos.size) {
            html += `<p class="ag-alerta">Atenção: ${[...invalidos].join(', ')} não existe na tabela. Ignore esse código e confira pela pesquisa.</p>`;
        }
        return html;
    }

    /* ---------- Chat ---------- */

    function mensagemHtml(m) {
        if (m.role === 'user') return `<div class="ag-msg ag-msg--user"><p>${esc(m.content)}</p></div>`;
        if (m.role === 'erro') return `<div class="ag-msg ag-msg--erro"><p>${esc(m.content)}</p></div>`;
        return `<div class="ag-msg ag-msg--bot">${formatar(m.content)}</div>`;
    }

    function renderChat() {
        const box = document.getElementById('agenteMsgs');
        if (!box) return;
        const vazio = `
            <div class="ag-vazio">
                <p>Descreva o documento e eu indico o código, os prazos e a destinação.</p>
                <p class="ag-exemplos">
                    <button type="button" data-ag-exemplo>Onde arquivo a frequência dos professores?</button>
                    <button type="button" data-ag-exemplo>Quanto tempo guardo nota fiscal?</button>
                    <button type="button" data-ag-exemplo>Ata da reunião da CIPA</button>
                </p>
            </div>`;
        box.innerHTML = (conversa.length ? conversa.map(mensagemHtml).join('') : vazio)
            + (ocupado ? '<div class="ag-msg ag-msg--bot ag-msg--wait"><p>Consultando a tabela…</p></div>' : '');
        box.scrollTop = box.scrollHeight;
        document.getElementById('agenteEnviar').disabled = ocupado;
    }

    async function enviar(texto) {
        const pergunta = String(texto || '').trim().slice(0, MAX_MSG);
        if (!pergunta || ocupado) return;
        const cand = candidatas(pergunta);
        conversa.push({ role: 'user', content: pergunta });
        salvarConversa();
        ocupado = true;
        renderChat();
        try {
            const hist = conversa.filter((m) => m.role === 'user' || m.role === 'assistant');
            const data = await chamar({ modo: 'chat', mensagens: hist, candidatas: cand });
            conversa.push({ role: 'assistant', content: data.texto });
        } catch (e) {
            conversa.push({ role: 'erro', content: e.message });
        }
        ocupado = false;
        salvarConversa();
        renderChat();
    }

    function abrir(aberto) {
        const panel = document.getElementById('agentePanel');
        const btn = document.getElementById('btnAgente');
        panel.hidden = !aberto;
        btn.setAttribute('aria-expanded', String(aberto));
        document.body.classList.toggle('has-agente', aberto);
        if (aberto) {
            renderChat();
            document.getElementById('agenteInput').focus();
        }
    }

    function montarPainel() {
        const toolbar = document.querySelector('.toolbar');
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.id = 'btnAgente';
        btn.className = 'btn btn--agente';
        btn.hidden = true;
        btn.setAttribute('aria-controls', 'agentePanel');
        btn.setAttribute('aria-expanded', 'false');
        btn.textContent = 'Assistente';
        toolbar.appendChild(btn);

        const panel = document.createElement('aside');
        panel.id = 'agentePanel';
        panel.className = 'agente';
        panel.hidden = true;
        panel.setAttribute('aria-label', 'Assistente de classificação');
        panel.innerHTML = `
            <div class="agente__head">
                <div>
                    <h2 class="agente__title">Assistente de classificação</h2>
                    <p class="agente__sub">Conversa só nesta aba: some ao fechar.</p>
                </div>
                <div class="agente__acts">
                    <button type="button" class="btn btn--small" data-ag-nova>Nova conversa</button>
                    <button type="button" class="agente__close" data-ag-fechar aria-label="Fechar">×</button>
                </div>
            </div>
            <div id="agenteMsgs" class="agente__msgs" aria-live="polite"></div>
            <form id="agenteForm" class="agente__form">
                <textarea id="agenteInput" rows="2" maxlength="${MAX_MSG}" placeholder="Ex.: currículo de estudante para estágio" aria-label="Sua pergunta"></textarea>
                <button type="submit" id="agenteEnviar" class="btn btn--primary">Enviar</button>
            </form>
            <p class="agente__nota">Não cole dados pessoais: descreva o tipo de documento. O assistente orienta; a eliminação depende da CADA.</p>`;
        document.body.appendChild(panel);

        btn.addEventListener('click', () => abrir(panel.hidden));
        panel.addEventListener('click', (e) => {
            if (e.target.closest('[data-ag-fechar]')) return abrir(false);
            if (e.target.closest('[data-ag-nova]')) return novaConversa();
            const ex = e.target.closest('[data-ag-exemplo]');
            if (ex) enviar(ex.textContent);
        });
        const input = panel.querySelector('#agenteInput');
        panel.querySelector('#agenteForm').addEventListener('submit', (e) => {
            e.preventDefault();
            const v = input.value;
            input.value = '';
            enviar(v);
        });
        input.addEventListener('keydown', (e) => {
            if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault();
                panel.querySelector('#agenteForm').requestSubmit();
            }
        });
    }

    /* ---------- Ajuda na pesquisa (só quando a pessoa pede) ---------- */

    function searchButtonHtml() {
        return '<button type="button" class="btn btn--agente" data-ag-pesquisa>Melhorar pesquisa com o assistente</button>';
    }

    function chip(label, attrs) {
        return `<button type="button" class="ag-chip" ${attrs}>${label}</button>`;
    }

    function searchPanelHtml(consulta) {
        if (!sugestao || sugestao.consulta !== consulta) return '';
        if (sugestao.estado === 'carregando') return '<div class="ag-sug"><p>O assistente está analisando a pesquisa…</p></div>';
        if (sugestao.estado === 'erro') return `<div class="ag-sug ag-sug--erro"><p>${esc(sugestao.erro)}</p></div>`;

        const d = sugestao.dados || {};
        const partes = [];
        const q = (s) => esc(String(s || '').slice(0, 120));
        if (d.correcao && d.correcao.trim().toLowerCase() !== consulta.toLowerCase()) {
            partes.push(`Você quis dizer ${chip(`<strong>${q(d.correcao)}</strong>`, `data-ag-consulta="${q(d.correcao)}"`)}?`);
        }
        if (d.consulta_sugerida && d.consulta_sugerida !== d.correcao) {
            partes.push(`Tente: ${chip(q(d.consulta_sugerida), `data-ag-consulta="${q(d.consulta_sugerida)}"`)}`);
        }
        const termos = (Array.isArray(d.termos) ? d.termos : []).slice(0, 5).filter(Boolean);
        if (termos.length) partes.push('Termos da tabela: ' + termos.map((t) => chip(q(t), `data-ag-consulta="${q(t)}"`)).join(' '));

        const f = d.filtros || {};
        const filtros = [];
        const areas = treeData ? treeData.filhos : [];
        const area = areas.find((a) => a.cod === f.area);
        if (area) filtros.push(chip(esc(area.descricao), `data-action="set-filter" data-key="area" data-value="${area.cod}"`));
        const fn = areas.flatMap((a) => a.filhos).find((x) => x.cod === f.funcao);
        if (fn) filtros.push(chip(`${fn.cod} – ${esc(fn.descricao.toLowerCase())}`, `data-action="set-filter" data-key="funcao" data-value="${fn.cod}"`));
        if (f.destinacao === 'eliminacao' || f.destinacao === 'permanente') {
            filtros.push(chip(f.destinacao === 'eliminacao' ? 'Eliminação' : 'Guarda permanente', `data-action="set-filter" data-key="destino" data-value="${f.destinacao}"`));
        }
        if (filtros.length) partes.push('Filtros sugeridos: ' + filtros.join(' '));

        const cods = (Array.isArray(d.codigos) ? d.codigos : []).map(String).filter((c) => docByCod(c)).slice(0, 5);
        if (cods.length) {
            partes.push('Mais prováveis: ' + cods.map((c) => chip(`${c} – ${esc(docByCod(c).descricao)}`, `data-gloss="${c}"`)).join(' '));
        }
        if (!partes.length) partes.push(esc(d.explicacao || 'A pesquisa já está boa; o assistente não tem sugestões.'));
        return `<div class="ag-sug"><p class="ag-sug__title">Sugestões do assistente</p>${partes.map((p) => `<p>${p}</p>`).join('')}</div>`;
    }

    async function melhorarPesquisa() {
        const consulta = document.getElementById('searchInput').value.trim();
        if (!consulta || (sugestao && sugestao.consulta === consulta && sugestao.estado !== 'erro')) return;
        sugestao = { consulta, estado: 'carregando' };
        renderSearchResults();
        try {
            const cand = recuperar(consulta).map(linhaCandidata);
            const data = await chamar({ modo: 'pesquisa', consulta, candidatas: cand });
            sugestao = { consulta, estado: 'ok', dados: data.json };
        } catch (e) {
            sugestao = { consulta, estado: 'erro', erro: e.message };
        }
        if (document.getElementById('searchInput').value.trim() === consulta) renderSearchResults();
    }

    function usarConsulta(texto) {
        const input = document.getElementById('searchInput');
        input.value = texto;
        handleSearch(texto);
        input.focus();
    }

    /* ---------- Início ---------- */

    document.addEventListener('DOMContentLoaded', () => {
        montarPainel();
        document.getElementById('listViewWrapper').addEventListener('click', (e) => {
            if (e.target.closest('[data-ag-pesquisa]')) return melhorarPesquisa();
            const c = e.target.closest('[data-ag-consulta]');
            if (c) usarConsulta(c.dataset.agConsulta);
        });
        verificar();
    });

    window.TTDAgente = {
        enabled: () => ativo,
        searchButtonHtml,
        searchPanelHtml,
        // para testes
        _formatar: formatar,
        _linhaCandidata: linhaCandidata
    };
})();
