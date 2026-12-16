'use strict';

/* ==========================================================================
   Motor de pesquisa da Tabela de Temporalidade
   --------------------------------------------------------------------------
   - Compara palavras inteiras (ou início de palavra), não pedaços de texto.
   - Palavras vazias (artigos, preposições, auxiliares...) têm peso baixíssimo
     e não são exigidas quando a consulta tem outras palavras.
   - Plural simples ("relatórios", "notificações") casa com o singular.
   - Resultados em níveis pelo lugar onde as palavras-chave aparecem:
       código > todas na descrição > parte na descrição > pasta > observação
   - Dentro de cada nível, a pontuação considera raridade da palavra (IDF),
     campo, palavra no início da descrição, frase na ordem e o tipo
     documental (processo, dossiê, documento, memorando...).
   ========================================================================== */

(function (root) {

    /* ---------- Configuração ---------- */

    // Palavras vazias do português (já sem acento e em minúsculas).
    const STOPWORDS = new Set([
        // artigos
        'o', 'a', 'os', 'as', 'um', 'uma', 'uns', 'umas',
        // preposições e contrações
        'de', 'do', 'da', 'dos', 'das', 'em', 'no', 'na', 'nos', 'nas',
        'num', 'numa', 'nuns', 'numas', 'dum', 'duma', 'duns', 'dumas',
        'ao', 'aos', 'a', 'as', 'por', 'pelo', 'pela', 'pelos', 'pelas', 'per',
        'para', 'pra', 'pro', 'pras', 'pros', 'com', 'sem', 'sob', 'sobre',
        'entre', 'ate', 'apos', 'ante', 'perante', 'desde', 'contra', 'tras',
        'deste', 'desta', 'destes', 'destas', 'desse', 'dessa', 'desses', 'dessas',
        'daquele', 'daquela', 'neste', 'nesta', 'nesse', 'nessa', 'naquele', 'naquela',
        'dele', 'dela', 'deles', 'delas', 'nele', 'nela',
        // conjunções
        'e', 'ou', 'mas', 'nem', 'que', 'se', 'como', 'porque', 'pois', 'quando',
        'conforme', 'enquanto', 'porem', 'todavia', 'portanto',
        // pronomes e determinantes comuns
        'este', 'esta', 'estes', 'estas', 'esse', 'essa', 'esses', 'essas',
        'aquele', 'aquela', 'aqueles', 'aquelas', 'isto', 'isso', 'aquilo',
        'seu', 'sua', 'seus', 'suas', 'meu', 'minha', 'qual', 'quais', 'cujo', 'cuja',
        'eu', 'ele', 'ela', 'eles', 'elas', 'voce', 'lhe', 'me', 'te',
        'outro', 'outra', 'outros', 'outras', 'mesmo', 'mesma', 'cada', 'todo', 'toda',
        'todos', 'todas', 'algum', 'alguma', 'nao', 'sim', 'ja', 'mais', 'menos', 'muito',
        // verbos auxiliares e de ligação
        'ser', 'sou', 'e', 'sao', 'era', 'eram', 'foi', 'foram', 'sera', 'serao', 'seja', 'sejam', 'sendo', 'sido',
        'estar', 'esta', 'estao', 'estava', 'estavam', 'esteve', 'estiver', 'estando',
        'ter', 'tem', 'tenho', 'tinha', 'tinham', 'teve', 'tiver', 'tendo', 'tido',
        'haver', 'ha', 'havia', 'houve', 'hajam', 'haja',
        'ir', 'vai', 'vou', 'vao', 'fica', 'ficar', 'deve', 'devem', 'pode', 'podem',
        // termos de pergunta / pedido
        'qual', 'onde', 'quanto', 'quantos', 'quero', 'preciso', 'procuro', 'gostaria'
    ]);

    // Tipos documentais com prioridade (boost). Quanto maior, mais sobe.
    const TYPE_WEIGHTS = {
        processo: 4,
        dossie: 3.5,
        documento: 3,
        memorando: 3,
        contrato: 2.5,
        projeto: 2,
        relatorio: 2,
        oficio: 2,
        prontuario: 2,
        expediente: 1.5
    };

    const SYNONYMS_MAP = {
        processo: ['expediente', 'autos', 'requerimento', 'dossie', 'procedimento', 'protocolo'],
        contrato: ['termo', 'convenio', 'acordo', 'ajuste'],
        relatorio: ['parecer', 'laudo', 'balanco', 'resumo'],
        oficio: ['carta', 'memorando', 'comunicado', 'notificacao'],
        dossie: ['prontuario', 'documentacao', 'colecao'],
        // Linguagem do dia a dia -> termos da tabela.
        ponto: ['frequencia'],
        holerite: ['contra', 'cheque', 'pagamento'],
        contracheque: ['holerite', 'cheque', 'pagamento'],
        licitacao: ['contratacao', 'pregao', 'licitante'],
        compra: ['contratacao', 'aquisicao'],
        bo: ['boletim', 'ocorrencia'],
        multa: ['infracao'],
        email: ['oficio', 'carta', 'correspondencia'],
        licenca: ['afastamento'],
        pasta: ['prontuario', 'dossie']
    };

    // Níveis de resultado, na ordem em que aparecem.
    const TIERS = [
        { key: 'cod',        label: 'Código correspondente' },
        { key: 'dest',       label: 'Folhas com a destinação final pedida' },
        { key: 'all-title',  label: 'Todas as palavras-chave na descrição' },
        { key: 'some-title', label: 'Parte das palavras-chave na descrição' },
        { key: 'glossary',   label: 'Encontrado pelo glossário (sinônimos e palavras-chave)' },
        { key: 'path',       label: 'Palavras-chave no nome da pasta' },
        { key: 'obs',        label: 'Palavras-chave apenas na observação' },
        { key: 'other-dest', label: 'Com outra destinação final' },
        { key: 'partial',    label: 'Resultados parciais (nem todas as palavras-chave)' }
    ];
    const TIER_ORDER = Object.fromEntries(TIERS.map((t, i) => [t.key, i]));

    const FIELD_WEIGHT = { title: 3, syn: 2.2, kw: 2, path: 1.5, obs: 1 };

    // Intenções reconhecidas na consulta ("posso eliminar", "guarda permanente", "quanto tempo").
    const INTENT_ELIM = new Set(['eliminar', 'elimino', 'eliminavel', 'eliminaveis', 'descartar', 'descarto',
        'descartavel', 'descartaveis', 'destruir', 'jogar', 'fora', 'fragmentar']);
    const INTENT_PERM_PHRASES = [['guarda', 'permanente'], ['guardar', 'sempre'], ['preservar'], ['preservacao'], ['nunca', 'eliminar']];
    const INTENT_PRAZO = new Set(['prazo', 'prazos', 'temporalidade', 'guardar', 'manter', 'arquivar', 'posso', 'devo']);
    const MATCH_QUALITY = { exact: 1, prefix: 0.85, synonym: 0.7, fuzzy: 0.6 };
    const STOPWORD_WEIGHT = 0.05;

    /* ---------- Texto ---------- */

    function normalize(text) {
        return String(text ?? '').normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase();
    }

    function words(text) {
        return normalize(text).match(/[a-z0-9]+/g) || [];
    }

    // Redução simples de plural para o singular.
    function stem(w) {
        if (w.length <= 3 || /\d/.test(w)) return w;
        if (w.endsWith('coes')) return w.slice(0, -4) + 'cao';
        if (w.endsWith('oes') || w.endsWith('aes')) return w.slice(0, -3) + 'ao';
        if (w.endsWith('ais')) return w.slice(0, -3) + 'al';
        if (w.endsWith('eis')) return w.slice(0, -3) + 'el';
        if (w.endsWith('ois')) return w.slice(0, -3) + 'ol';
        if (w.endsWith('ns')) return w.slice(0, -2) + 'm';
        if (w.endsWith('res') || w.endsWith('zes')) return w.slice(0, -2);
        if (w.endsWith('s') && !w.endsWith('ss') && !w.endsWith('is') && !w.endsWith('us')) return w.slice(0, -1);
        return w;
    }

    function levenshtein(a, b) {
        if (Math.abs(a.length - b.length) > 2) return 99;
        let prev = Array.from({ length: b.length + 1 }, (_, j) => j);
        for (let i = 1; i <= a.length; i++) {
            const cur = [i];
            for (let j = 1; j <= b.length; j++) {
                cur[j] = Math.min(prev[j] + 1, cur[j - 1] + 1, prev[j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1));
            }
            prev = cur;
        }
        return prev[b.length];
    }

    /* ---------- Índice ---------- */

    function fieldTokens(text) {
        return words(text).map(stem);
    }

    function createIndex(docs, getPath, glossario) {
        const vocab = new Set();
        const folhas = (glossario && glossario.folhas) || {};
        const items = docs.map((doc) => {
            const title = fieldTokens(doc.descricao);
            const path = fieldTokens(getPath(doc).join(' '));
            const obs = fieldTokens(doc.documento && doc.documento.obs);
            const g = folhas[doc.cod] || null;
            // Sinônimos da tipologia e palavras-chave com peso, vindos do glossário.
            const synList = g ? (g.sinonimos || []).map((t) => ({ text: t, toks: fieldTokens(t) })) : [];
            const syn = synList.flatMap((x) => x.toks);
            const kw = new Map();
            const kwList = g ? (g.palavras_chave || []).map((k) => ({ text: k.termo, peso: Number(k.peso) || 0, toks: fieldTokens(k.termo) })) : [];
            kwList.forEach((k) => k.toks.forEach((t) => {
                if (!STOPWORDS.has(t) && (kw.get(t) || 0) < k.peso) kw.set(t, k.peso);
            }));
            [title, path, obs, syn, Array.from(kw.keys())].forEach((f) => f.forEach((t) => vocab.add(t)));
            const titleWords = words(doc.descricao);
            return {
                doc,
                cod: normalize(doc.cod),
                title, path, obs,
                syn, synList, kw, kwList,
                gloss: g,
                elim: !!(doc.documento && doc.documento.eliminacao),
                type: typeBoost(titleWords, words(doc.documento && doc.documento.obs))
            };
        });
        return { items, vocab: Array.from(vocab), N: items.length };
    }

    function typeBoost(titleWords, obsWords) {
        const first = stem(titleWords[0] || '');
        if (TYPE_WEIGHTS[first]) return TYPE_WEIGHTS[first] * 0.5;
        let best = 0;
        titleWords.forEach((w) => { best = Math.max(best, (TYPE_WEIGHTS[stem(w)] || 0) * 0.25); });
        obsWords.forEach((w) => { best = Math.max(best, (TYPE_WEIGHTS[stem(w)] || 0) * 0.1); });
        return best;
    }

    /* ---------- Consulta ---------- */

    function detectIntent(rest) {
        let destino = null;
        let prazo = false;
        const drop = new Set();
        INTENT_PERM_PHRASES.forEach((ph) => {
            for (let i = 0; i + ph.length <= rest.length; i++) {
                if (ph.every((w, k) => rest[i + k] === w)) {
                    destino = 'permanente';
                    ph.forEach((_, k) => drop.add(i + k));
                }
            }
        });
        rest.forEach((t, i) => {
            if (INTENT_ELIM.has(t) && !destino) { destino = 'eliminacao'; drop.add(i); }
            if (INTENT_PRAZO.has(t)) { prazo = true; drop.add(i); }
        });
        // "quanto tempo" = pergunta de prazo
        rest.forEach((t, i) => { if (t === 'tempo' && rest[i - 1] === 'quanto') { prazo = true; drop.add(i); } });
        return { destino, prazo, words: rest.filter((_, i) => drop.has(i)), rest: rest.filter((_, i) => !drop.has(i)) };
    }

    function parseQuery(query) {
        const raw = normalize(query).match(/[a-z0-9]+(?:\.[0-9]+)*\.?/g) || [];
        const codes = raw.filter((t) => /^\d+(\.\d+)*\.?$/.test(t) && (t.includes('.') || t.length >= 3));
        const all = raw.filter((t) => !codes.includes(t)).flatMap((t) => t.split('.')).filter(Boolean);
        const intent = detectIntent(all);
        const rest = intent.rest;
        const content = rest.filter((t) => !STOPWORDS.has(t));
        const ignored = rest.filter((t) => STOPWORDS.has(t));
        // Só palavras vazias: usa-as mesmo assim, com peso baixíssimo.
        const hasIntent = !!intent.destino || intent.prazo;
        const onlyStop = content.length === 0 && codes.length === 0 && ignored.length > 0 && !hasIntent;
        const terms = (onlyStop ? ignored : content).map((t) => ({
            raw: t,
            stem: stem(t),
            stop: onlyStop
        }));
        return {
            terms,
            codes: codes.map((c) => c.replace(/\.$/, '')),
            ignored: onlyStop ? [] : ignored,
            intent: { destino: intent.destino, prazo: intent.prazo, words: intent.words }
        };
    }

    // Para cada termo, mapeia palavras do vocabulário -> qualidade do casamento.
    function expandTerm(term, vocab) {
        const map = new Map();
        const put = (tok, q) => { if ((map.get(tok) || 0) < q) map.set(tok, q); };
        const s = term.stem;

        if (term.stop) {
            vocab.forEach((tok) => { if (tok === term.raw) put(tok, MATCH_QUALITY.exact); });
            return map;
        }

        const syns = (SYNONYMS_MAP[s] || SYNONYMS_MAP[term.raw] || []).map(stem);
        vocab.forEach((tok) => {
            if (tok === s || tok === term.raw) put(tok, MATCH_QUALITY.exact);
            else if (s.length >= 3 && tok.startsWith(s)) put(tok, MATCH_QUALITY.prefix);
            syns.forEach((sy) => {
                if (tok === sy || (sy.length >= 4 && tok.startsWith(sy))) put(tok, MATCH_QUALITY.synonym);
            });
        });
        if (s.length >= 5 && !map.has(s)) {
            const maxD = s.length > 7 ? 2 : 1;
            vocab.forEach((tok) => {
                if (!map.has(tok) && tok.length >= 4 && levenshtein(tok, s) <= maxD) put(tok, MATCH_QUALITY.fuzzy);
            });
        }
        return map;
    }

    function bestIn(tokens, map) {
        let best = 0;
        const positions = [];
        tokens.forEach((t, i) => {
            const q = map.get(t);
            if (q) {
                if (q > best) best = q;
                positions.push(i);
            }
        });
        return { q: best, positions };
    }

    function bestKw(kw, map) {
        let best = 0;
        kw.forEach((peso, t) => {
            const q = map.get(t);
            if (q && q * peso > best) best = q * peso;
        });
        return best;
    }

    // Explica por que uma folha veio pelo glossário.
    function glossaryReason(it, maps) {
        const hit = (toks) => toks.some((t) => maps.some((m) => m.has(t)));
        const syn = it.synList.find((x) => hit(x.toks));
        if (syn) return { tipo: 'sinônimo', texto: syn.text };
        const kw = it.kwList.filter((k) => hit(k.toks)).sort((a, b) => b.peso - a.peso)[0];
        if (kw) return { tipo: 'palavra-chave', texto: kw.text, peso: kw.peso };
        return null;
    }

    function search(index, query) {
        const parsed = parseQuery(query);
        const { terms, codes, intent } = parsed;
        const destino = intent.destino;
        if (!terms.length && !codes.length && !destino) {
            return { results: [], parsed, partial: false, matchedWords: [] };
        }

        const maps = terms.map((t) => expandTerm(t, index.vocab));

        // Avalia cada folha.
        const evals = [];
        index.items.forEach((it) => {
            const codeHit = codes.length > 0 && codes.some((c) => it.cod.startsWith(c));
            if (codes.length && !codeHit) return;

            // Só a intenção ("o que posso eliminar"): filtra pela destinação.
            if (!terms.length && !codes.length && destino && (destino === 'eliminacao') !== it.elim) return;

            const per = maps.map((m) => ({
                title: bestIn(it.title, m),
                syn: bestIn(it.syn, m),
                kw: bestKw(it.kw, m),
                path: bestIn(it.path, m),
                obs: bestIn(it.obs, m)
            }));
            const hits = per.map((p) => p.title.q > 0 || p.syn.q > 0 || p.kw > 0 || p.path.q > 0 || p.obs.q > 0);
            const hitCount = hits.filter(Boolean).length;
            if (terms.length && hitCount === 0) return;
            evals.push({ it, per, hits, hitCount, codeHit });
        });

        // Exige todas as palavras-chave; se nada casar, aceita resultados parciais.
        // Folhas que casam só parte delas entram num nível final, limitado.
        let pool = evals.filter((e) => e.hitCount === terms.length);
        const partialPool = terms.length > 1 && (terms.length >= 3 || pool.length === 0)
            ? evals.filter((e) => e.hitCount < terms.length && e.hitCount >= Math.ceil(terms.length / 2))
            : [];
        const partial = pool.length === 0 && partialPool.length > 0;

        // Raridade de cada termo (IDF) dentro do conjunto de folhas.
        const N = index.N;
        const idf = terms.map((t, k) => {
            if (t.stop) return STOPWORD_WEIGHT;
            const df = evals.filter((e) => e.hits[k]).length || 1;
            return Math.log(1 + N / df);
        });

        const matched = new Set();
        const scoreOf = (e) => {
            let score = 0;
            let inTitle = 0, inPath = 0, inGloss = 0;
            e.per.forEach((p, k) => {
                const w = idf[k];
                const best = Math.max(
                    p.title.q * FIELD_WEIGHT.title,
                    p.syn.q * FIELD_WEIGHT.syn,
                    p.kw * FIELD_WEIGHT.kw,
                    p.path.q * FIELD_WEIGHT.path,
                    p.obs.q * FIELD_WEIGHT.obs
                );
                score += w * best;
                // Reforço pequeno: a palavra também é palavra-chave forte da folha.
                score += w * 0.3 * p.kw;
                if (p.title.q) inTitle++;
                if (p.path.q) inPath++;
                if (p.syn.q || p.kw >= 0.6) inGloss++;
            });

            const titleIdx = e.per.map((p) => p.title.positions);
            // Palavra-chave logo no início da descrição.
            if (titleIdx.some((pos) => pos.includes(0))) score += terms[0] && terms[0].stop ? 0.1 : 1.5;
            // Palavras-chave na mesma ordem e próximas (ex.: "folha ... pagamento").
            for (let k = 1; k < titleIdx.length; k++) {
                if (titleIdx[k - 1].some((a) => titleIdx[k].some((b) => b > a && b - a <= 3))) score += 2;
            }
            // Descrição que começa exatamente pela consulta (ex.: "Folha de pagamento ...").
            if (terms.length > 1 && !terms[0].stop) {
                const head = e.it.title.filter((t) => !STOPWORDS.has(t)).slice(0, terms.length);
                if (head.length === terms.length && head.every((t, k) => maps[k].get(t))) score += 2.5;
            }
            // Cobertura: proporção das palavras-chave presentes na descrição.
            if (terms.length) score += 2 * (inTitle / terms.length);
            // Descrições mais curtas e diretas sobem um pouco.
            score += 1 / (1 + e.it.title.length);
            // Tipo documental prioritário.
            score += e.it.type;
            if (e.codeHit) score += 10;
            // Intenção de destinação: sobe quem bate com o pedido.
            if (destino && (destino === 'eliminacao') === e.it.elim) score += 4;

            let tier;
            if (e.codeHit && !terms.length) tier = 'cod';
            else if (!terms.length) tier = 'dest';
            else if (inTitle === terms.length) tier = e.codeHit ? 'cod' : 'all-title';
            else if (inTitle > 0) tier = 'some-title';
            else if (inGloss > 0) tier = 'glossary';
            else if (inPath > 0) tier = 'path';
            else tier = 'obs';

            if (e.hitCount < terms.length) tier = 'partial';
            const via = (tier === 'glossary' || tier === 'partial' || tier === 'some-title') ? glossaryReason(e.it, maps) : null;
            return { doc: e.it.doc, score, tier, via, gloss: e.it.gloss };
        };

        let results = pool.map(scoreOf);
        // Com intenção de destinação e outras palavras, quem não bate vai para o fim.
        if (destino && terms.length) {
            const want = destino === 'eliminacao';
            results.forEach((r) => { if (!!r.doc.documento.eliminacao !== want && r.tier !== 'partial') r.tier = 'other-dest'; });
        }
        const partials = partialPool.map(scoreOf).sort((a, b) => b.score - a.score);
        // Com poucos resultados completos, mostra mais parciais.
        const partialLimit = pool.length < 10 ? 30 : 10;
        results.push(...partials.slice(0, partialLimit));

        results.sort((a, b) =>
            TIER_ORDER[a.tier] - TIER_ORDER[b.tier] ||
            b.score - a.score ||
            String(a.doc.cod).localeCompare(String(b.doc.cod))
        );

        // Palavras realmente casadas, para destacar no texto.
        maps.forEach((m) => m.forEach((q, tok) => matched.add(tok)));
        return { results, parsed, partial, matchedWords: Array.from(matched) };
    }

    /* ---------- Recuperação para o assistente ---------- */

    // A busca da frase inteira exige quase todas as palavras; aqui somam-se as
    // folhas que casam com mais palavras soltas e as melhores de cada palavra,
    // para o modelo ver também a outra função (ex.: "frequência dos professores"
    // traz a frequência de servidor, do RH, além da Educação).
    function retrieve(index, text, max = 14) {
        const docsOf = (q) => (String(q || '').trim() ? search(index, q).results.map((r) => r.doc) : []);
        const whole = docsOf(text);
        const terms = parseQuery(text).terms.filter((t) => !t.stop).map((t) => t.raw);
        const tally = new Map();
        const best = [];
        terms.forEach((t) => {
            const docs = docsOf(t).slice(0, 60);
            best.push(docs.slice(0, 3));
            docs.forEach((d, i) => {
                const s = tally.get(d) || { n: 0, r: 0 };
                s.n += 1;
                s.r += 1 / (i + 5);
                tally.set(d, s);
            });
        });
        const summed = [...tally.entries()].sort((a, b) => b[1].n - a[1].n || b[1].r - a[1].r).map((e) => e[0]);
        const out = [];
        const add = (d) => { if (d && out.length < max && !out.includes(d)) out.push(d); };
        whole.slice(0, 6).forEach(add);
        summed.forEach((d) => { if (out.length < 10) add(d); });
        for (let k = 0; k < 3; k++) best.forEach((l) => add(l[k]));
        whole.slice(6).forEach(add);
        summed.forEach(add);
        return out;
    }

    /* ---------- Destaque ---------- */

    function esc(value) {
        return String(value ?? '').replace(/[&<>"']/g, (c) => (
            { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]
        ));
    }

    // Marca no texto as palavras que casaram com a consulta.
    function highlight(text, matched) {
        const s = String(text ?? '');
        if (!matched || !matched.size) return esc(s);
        let out = '';
        let last = 0;
        s.replace(/[\p{L}\p{N}]+/gu, (word, idx) => {
            const n = normalize(word);
            if (matched.has(stem(n)) || matched.has(n)) {
                out += esc(s.slice(last, idx)) + '<mark>' + esc(word) + '</mark>';
                last = idx + word.length;
            }
            return word;
        });
        return out + esc(s.slice(last));
    }

    /* ---------- Motor (estado) usado pelo app ---------- */

    // O app chama init() com as folhas; o glossário é carregado aqui e,
    // quando chega, o índice é refeito com sinônimos e palavras-chave.
    const engine = {
        index: null,
        glossario: null,
        matched: new Set(),
        _docs: [],
        _getPath: null,

        init(docs, getPath, glossarioUrl = 'glossario.json') {
            this._docs = docs;
            this._getPath = getPath;
            this.index = createIndex(docs, getPath, null);
            if (typeof fetch !== 'function' || !glossarioUrl) return Promise.resolve(false);
            return fetch(glossarioUrl)
                .then((r) => (r.ok ? r.json() : null))
                .then((g) => {
                    if (!g || !g.folhas) return false;
                    this.useGlossary(g);
                    return true;
                })
                .catch(() => false);
        },

        useGlossary(g) {
            this.glossario = g;
            this.index = createIndex(this._docs, this._getPath, g);
        },

        hasGlossary() { return !!this.glossario; },

        entry(cod) {
            return (this.glossario && this.glossario.folhas && this.glossario.folhas[cod]) || null;
        },

        query(text) {
            if (!this.index || !String(text || '').trim()) {
                this.matched = new Set();
                return null;
            }
            const out = search(this.index, text);
            this.matched = new Set(out.matchedWords);
            return out;
        },

        clear() { this.matched = new Set(); },

        highlight(text) { return highlight(text, this.matched); }
    };

    const api = {
        STOPWORDS, TYPE_WEIGHTS, SYNONYMS_MAP, TIERS,
        normalize, words, stem, esc, parseQuery, createIndex, search, retrieve, highlight,
        engine
    };
    if (typeof module !== 'undefined' && module.exports) module.exports = api;
    else root.TTDSearch = api;

})(typeof window !== 'undefined' ? window : globalThis);
