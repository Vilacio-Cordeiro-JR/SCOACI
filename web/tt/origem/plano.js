'use strict';

/* ==========================================================================
   Plano de classificação (Decreto n. 4.999/2025, Anexo I)

   Mostra a árvore como o decreto a publica: Função > Subfunção > Atividade >
   Tipologias, com o escopo de cada função e subfunção, um sumário lateral
   para saltar entre classes e, opcionalmente, os prazos e a destinação.

   Usa o que app.js já define no escopo global (treeData, esc, hasDoc,
   formatPrazo, destInfo, favoriteDocs, LABELS), por isso é carregado depois.
   ========================================================================== */

(function () {
    const LEVELS = { 3: 'Função', 6: 'Subfunção', 9: 'Atividade' };
    const AREA_TITLES = { MEIO: 'Atividades-meio', FIM: 'Atividades-fim' };

    const openActs = new Set();          // atividades abertas (sobrevivem a re-renderizações)
    let showPrazos = localStorage.getItem('plano_prazos') !== '0';
    let pendingGoto = null;              // classe/tipologia a mostrar depois de renderizar
    let bound = false;

    const levelOf = (cod) => (/^\d/.test(cod || '') ? LEVELS[String(cod).length] : '') || '';
    const anchor = (cod) => `plano-${cod}`;

    function countDocs(node) {
        if (hasDoc(node)) return 1;
        return (node.filhos || []).reduce((n, c) => n + countDocs(c), 0);
    }

    function stats() {
        const s = { funcoes: 0, subfuncoes: 0, atividades: 0, tipologias: 0 };
        (function walk(n) {
            const lvl = levelOf(n.cod);
            if (hasDoc(n)) s.tipologias++;
            else if (lvl === 'Função') s.funcoes++;
            else if (lvl === 'Subfunção') s.subfuncoes++;
            else if (lvl === 'Atividade') s.atividades++;
            (n.filhos || []).forEach(walk);
        })(treeData);
        return s;
    }

    /* ---------- Sumário ---------- */

    function tocHtml() {
        return (treeData.filhos || []).map((area) => `
            <p class="plan-toc__area">${esc(AREA_TITLES[area.cod] || area.descricao)}</p>
            <ul class="plan-toc__list">
                ${(area.filhos || []).map((fn) => `
                <li>
                    <a href="#${anchor(fn.cod)}" data-plan-goto="${esc(fn.cod)}" class="plan-toc__fn">
                        <span class="plan-toc__cod">${esc(fn.cod)}</span>${esc(fn.descricao)}
                    </a>
                    <ul>
                        ${(fn.filhos || []).map((sf) => `
                        <li><a href="#${anchor(sf.cod)}" data-plan-goto="${esc(sf.cod)}">
                            <span class="plan-toc__cod">${esc(sf.cod)}</span>${esc(sf.descricao)}
                        </a></li>`).join('')}
                    </ul>
                </li>`).join('')}
            </ul>`).join('');
    }

    function jumpSelectHtml() {
        const opts = [];
        (treeData.filhos || []).forEach((area) => {
            opts.push(`<optgroup label="${esc(AREA_TITLES[area.cod] || area.descricao)}">`);
            (area.filhos || []).forEach((fn) => {
                opts.push(`<option value="${esc(fn.cod)}">${esc(fn.cod)} ${esc(fn.descricao)}</option>`);
                (fn.filhos || []).forEach((sf) => {
                    opts.push(`<option value="${esc(sf.cod)}">  ${esc(sf.cod)} ${esc(sf.descricao)}</option>`);
                });
            });
            opts.push('</optgroup>');
        });
        return `<label class="plan-jump"><span>Ir para</span>
            <select data-plan-jump><option value="">Função ou subfunção…</option>${opts.join('')}</select></label>`;
    }

    /* ---------- Corpo do plano ---------- */

    function prazoChips(d) {
        if (d.inativo) return '';
        const dest = destInfo(d);
        return `
            <span class="pd__prazos">
                <span title="${esc(LABELS.vigencia)}"><abbr>Vig.</abbr> ${esc(formatPrazo(d.prazo_vigencia))}</span>
                <span title="${esc(LABELS.arquivo)}"><abbr>Arq.</abbr> ${esc(formatPrazo(d.unidade_atribuicao_arquivistica))}</span>
            </span>
            <span class="pd__dest dest ${dest.cls}">${esc(dest.short)}</span>`;
    }

    function docRowHtml(node) {
        const d = node.documento;
        const fav = favoriteDocs.has(node.cod);
        const inativo = d.inativo
            ? `<span class="pd__inativo">Inativado${d.substituido_por ? ` · use <button type="button" class="pd__link" data-plan-goto="${esc(d.substituido_por)}">${esc(d.substituido_por)}</button>` : ''}</span>`
            : '';
        return `
            <li class="pd${d.inativo ? ' pd--inativo' : ''}" id="${anchor(node.cod)}">
                <code class="pd__cod">${esc(node.cod)}</code>
                <span class="pd__name">
                    <button type="button" class="pd__title" data-gloss="${esc(node.cod)}" title="Ver o que é esta tipologia (glossário)">${esc(node.descricao)}</button>
                    ${inativo}
                </span>
                ${prazoChips(d)}
                <button type="button" class="btn-fav ${fav ? 'is-fav' : ''}" data-fav="${esc(node.cod)}" aria-pressed="${fav}" title="${fav ? 'Remover dos favoritos' : 'Adicionar aos favoritos'}">${fav ? '★' : '☆'}</button>
            </li>`;
    }

    function activityHtml(act) {
        const docs = (act.filhos || []).filter(hasDoc);
        const open = openActs.has(act.cod);
        return `
            <details class="pa" id="${anchor(act.cod)}" data-plan-act="${esc(act.cod)}"${open ? ' open' : ''}>
                <summary class="pa__head">
                    <span class="plan-lvl">Atividade</span>
                    <code class="plan-cod">${esc(act.cod)}</code>
                    <span class="pa__name">${esc(act.descricao)}</span>
                    <span class="plan-count">${plural(docs.length, 'tipologia', 'tipologias')}</span>
                </summary>
                <ol class="pd-list">${docs.map(docRowHtml).join('')}</ol>
            </details>`;
    }

    function classHtml(node) {
        const lvl = levelOf(node.cod);
        if (lvl === 'Atividade') return activityHtml(node);
        const isFn = lvl === 'Função';
        const kids = (node.filhos || []).filter((c) => !hasDoc(c));
        return `
            <section class="${isFn ? 'pf' : 'ps'}" id="${anchor(node.cod)}">
                <header class="${isFn ? 'pf__head' : 'ps__head'}">
                    <span class="plan-lvl">${lvl}</span>
                    <code class="plan-cod">${esc(node.cod)}</code>
                    <h${isFn ? 3 : 4} class="plan-name">${esc(node.descricao)}</h${isFn ? 3 : 4}>
                    <span class="plan-count">${plural(countDocs(node), 'tipologia', 'tipologias')}</span>
                </header>
                ${node.escopo ? `<p class="plan-escopo">${esc(node.escopo)}</p>` : ''}
                <div class="${isFn ? 'pf__body' : 'ps__body'}">${kids.map(classHtml).join('')}</div>
            </section>`;
    }

    function bodyHtml() {
        return (treeData.filhos || []).map((area) => `
            <section class="plan-area" id="${anchor(area.cod)}">
                <h2 class="plan-area__title">${esc(AREA_TITLES[area.cod] || area.descricao)}</h2>
                ${(area.filhos || []).map(classHtml).join('')}
            </section>`).join('');
    }

    function render(container) {
        if (!treeData) return;
        const prevScroll = container.querySelector('.plan__doc') ? container.querySelector('.plan__doc').scrollTop : 0;
        const s = stats();
        container.innerHTML = `
            <div class="plan${showPrazos ? '' : ' plan--sem-prazos'}">
                <aside class="plan__toc" aria-label="Sumário do plano de classificação">
                    <p class="plan__toc-title">Sumário</p>
                    <nav>${tocHtml()}</nav>
                </aside>
                <div class="plan__doc">
                    <div class="plan__bar">
                        <div>
                            <h2 class="list-head__title">Plano de classificação de documentos</h2>
                            <p class="list-head__hint">${treeData.fonte ? esc(treeData.fonte.split(' (')[0]) + ' · ' : ''}${plural(s.funcoes, 'função', 'funções')}, ${plural(s.subfuncoes, 'subfunção', 'subfunções')}, ${plural(s.atividades, 'atividade', 'atividades')} e ${plural(s.tipologias, 'tipologia', 'tipologias')}.</p>
                        </div>
                        <div class="list-actions">
                            ${jumpSelectHtml()}
                            <label class="plan-switch"><input type="checkbox" data-plan-prazos${showPrazos ? ' checked' : ''}> Prazos e destinação</label>
                            <button type="button" class="btn" data-plan-action="expand">Expandir tudo</button>
                            <button type="button" class="btn" data-plan-action="collapse">Recolher tudo</button>
                            <button type="button" class="btn" data-plan-action="print">Imprimir</button>
                        </div>
                    </div>
                    <p class="plan-legend">Código: <code>função</code>.<code>subfunção</code>.<code>atividade</code>.<code>tipologia</code>. Clique numa atividade para ver as tipologias e no nome da tipologia para abrir o glossário.</p>
                    ${bodyHtml()}
                </div>
            </div>`;
        bind(container);
        const doc = container.querySelector('.plan__doc');
        if (pendingGoto) {
            const cod = pendingGoto;
            pendingGoto = null;
            requestAnimationFrame(() => reveal(container, cod, false));
        } else {
            doc.scrollTop = prevScroll;
        }
    }

    /* ---------- Navegação dentro do plano ---------- */

    function activityOf(cod) {
        const parts = String(cod).split('.');
        return parts.length >= 3 ? parts.slice(0, 3).join('.') : null;
    }

    function reveal(container, cod, smooth = true) {
        const act = activityOf(cod);
        if (act) {
            openActs.add(act);
            const det = container.querySelector(`[data-plan-act="${CSS.escape(act)}"]`);
            if (det) det.open = true;
        }
        const el = document.getElementById(anchor(cod));
        if (!el) return;
        el.scrollIntoView({ block: 'start', behavior: smooth ? 'smooth' : 'auto' });
        el.classList.remove('is-flash');
        void el.offsetWidth;   // reinicia a animação
        el.classList.add('is-flash');
        if (history.replaceState) history.replaceState(null, '', `#plano/${cod}`);
    }

    function bind(container) {
        if (bound) return;
        bound = true;

        container.addEventListener('toggle', (e) => {
            const det = e.target.closest && e.target.closest('[data-plan-act]');
            if (!det) return;
            if (det.open) openActs.add(det.dataset.planAct);
            else openActs.delete(det.dataset.planAct);
        }, true);

        container.addEventListener('change', (e) => {
            if (e.target.matches('[data-plan-prazos]')) {
                showPrazos = e.target.checked;
                localStorage.setItem('plano_prazos', showPrazos ? '1' : '0');
                container.querySelector('.plan').classList.toggle('plan--sem-prazos', !showPrazos);
            } else if (e.target.matches('[data-plan-jump]') && e.target.value) {
                reveal(container, e.target.value);
                e.target.value = '';
            }
        });

        container.addEventListener('click', (e) => {
            const action = e.target.closest('[data-plan-action]');
            if (!action) return;
            const all = container.querySelectorAll('[data-plan-act]');
            if (action.dataset.planAction === 'print') return window.print();
            const open = action.dataset.planAction === 'expand';
            all.forEach((det) => {
                det.open = open;
                if (open) openActs.add(det.dataset.planAct); else openActs.delete(det.dataset.planAct);
            });
        });

        // Na impressão o plano sai inteiro, com todas as atividades abertas.
        let printSnapshot = null;
        window.addEventListener('beforeprint', () => {
            const all = container.querySelectorAll('[data-plan-act]');
            if (!all.length || container.hidden) return;
            printSnapshot = Array.from(all).map((d) => d.open);
            all.forEach((d) => { d.open = true; });
        });
        window.addEventListener('afterprint', () => {
            if (!printSnapshot) return;
            container.querySelectorAll('[data-plan-act]').forEach((d, i) => { d.open = printSnapshot[i]; });
            printSnapshot = null;
        });
    }

    // Mostra uma classe ou tipologia no plano a partir de qualquer parte do site.
    function goto(cod) {
        pendingGoto = cod;
        const container = document.getElementById('planWrapper');
        if (!container.hidden && container.querySelector('.plan')) {
            pendingGoto = null;
            reveal(container, cod);
        }
        return cod;
    }

    function codFromHash() {
        const m = /^#plano(?:\/([\d.]+))?$/.exec(location.hash || '');
        return m ? (m[1] || '') : null;
    }

    window.TTDPlano = { render, goto, codFromHash };
})();
