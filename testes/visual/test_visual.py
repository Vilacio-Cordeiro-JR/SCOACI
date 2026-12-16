"""
Testes VISUAIS e de fluxo no navegador (Playwright + Chrome).

  SCOACI_URL=http://localhost:8080 SCOACI_CAPTCHA=TESTE python3 testes/visual/test_visual.py [--atualizar] [--offline]

Pré-requisito: servidor rodando com CAPTCHA_RESPOSTA_TESTE=<mesmo valor> (nunca em produção) e banco de teste.
- Compara cada tela com a imagem de referência em testes/visual/referencia/ (tolerância de 1,5% dos pixels).
  --atualizar  regrava as referências (use depois de conferir as telas a olho).
  --offline    ignora erros causados por CDN inacessível (Tailwind/Chart.js) em ambientes sem internet.
- Verifica: captcha antes do login, telas internas ausentes da página pública, /app bloqueado sem sessão,
  navegação por todas as telas sem erros de JavaScript.
"""
import os, re, sys, urllib.request
from pathlib import Path
from playwright.sync_api import sync_playwright
from PIL import Image, ImageChops

BASE = os.environ.get('SCOACI_URL', 'http://localhost:8080').rstrip('/')
RESP = os.environ.get('SCOACI_CAPTCHA', 'TESTE')
ATUALIZAR, OFFLINE = '--atualizar' in sys.argv, '--offline' in sys.argv
REF = Path(__file__).parent / 'referencia'; REF.mkdir(exist_ok=True)
SAIDA = Path(__file__).parent / 'saida'; SAIDA.mkdir(exist_ok=True)
TELAS = ['dashboard', 'rearquivo', 'desarquivo', 'perdidos', 'caixas', 'mapa', 'temporalidade', 'ttcasos', 'usuarios', 'os', 'manual']
falhas = []

def checar(cond, msg):
    print(('  ok   ' if cond else '  FALHA ') + msg)
    if not cond: falhas.append(msg)

def comparar(nome, pg):
    atual = SAIDA / f'{nome}.png'
    pg.screenshot(path=str(atual), full_page=False)
    ref = REF / f'{nome}.png'
    if ATUALIZAR or not ref.exists():
        ref.write_bytes(atual.read_bytes()); print(f'  ref  referência gravada: {ref.name}'); return
    a, b = Image.open(ref).convert('RGB'), Image.open(atual).convert('RGB')
    if a.size != b.size:
        checar(False, f'{nome}: tamanho mudou {a.size} -> {b.size}'); return
    dif = ImageChops.difference(a, b).convert('L').point(lambda v: 255 if v > 24 else 0)
    proporcao = sum(1 for v in dif.getdata() if v) / (a.size[0] * a.size[1])
    if proporcao > 0.015: dif.save(SAIDA / f'{nome}-diferenca.png')
    checar(proporcao <= 0.015, f'{nome}: {proporcao:.2%} dos pixels diferentes da referência')

def erro_relevante(e):
    if not OFFLINE: return True
    return not any(s in e for s in ('Chart is not defined', 'tailwind', 'ERR_TUNNEL', 'Failed to load resource'))

with sync_playwright() as p:
    nav = p.chromium.launch(executable_path=os.environ.get('CHROME', '/usr/bin/google-chrome'), args=['--no-sandbox'])
    ctx = nav.new_context(viewport={'width': 1360, 'height': 760}, locale='pt-BR', timezone_id='America/Sao_Paulo')
    pg = ctx.new_page(); erros = []
    pg.on('pageerror', lambda e: erros.append(str(e)))

    print('1. Página pública')
    html = urllib.request.urlopen(BASE + '/').read().decode()
    checar(not re.search(r'id="view-[a-z]', html), 'página pública não contém nenhuma tela interna')
    checar('id="portaoSeguranca"' in html and 'id="telaLogin"' in html, 'página pública tem captcha e login')
    r = ctx.request.get(BASE + '/app', max_redirects=0)
    checar(r.status == 302, f'/app sem sessão redireciona (HTTP {r.status})')

    print('2. Captcha antes do login')
    pg.goto(BASE + '/'); pg.wait_for_timeout(1500)
    checar(pg.is_visible('#portaoSeguranca'), 'verificação de segurança aparece primeiro')
    comparar('entrada-captcha', pg)
    pg.fill('#portaoResposta', 'errado'); pg.click('#portaoEnviar'); pg.wait_for_timeout(700)
    checar(pg.is_visible('#portaoSeguranca'), 'resposta errada não libera')
    pg.fill('#portaoResposta', RESP.lower()); pg.click('#portaoEnviar'); pg.wait_for_timeout(1000)
    checar(not pg.is_visible('#portaoSeguranca'), 'resposta certa libera o login')
    if pg.is_visible('#modalPadrao'): pg.evaluate('Modal.fechar(true)'); pg.wait_for_timeout(300)
    opcoes = pg.eval_on_selector('#loginNomeSelect', 's=>[...s.options].map(o=>o.value)')
    checar('Administrador' in opcoes, 'lista de usuários carregada após o captcha')
    comparar('login', pg)

    print('3. Login e área protegida')
    pg.select_option('#loginNomeSelect', 'Administrador'); pg.fill('#loginSenha', os.environ.get('SCOACI_SENHA', '1234'))
    pg.evaluate("document.getElementById('formLogin').requestSubmit()")
    pg.wait_for_url('**/app**', timeout=15000); pg.wait_for_timeout(2000)
    checar('/app' in pg.url, 'login leva para /app')
    # Senha inicial: o sistema exige a troca antes de liberar qualquer tela (auditoria S2).
    if pg.is_visible('#modalConta'):
        checar(not pg.is_visible('#contaCancelar'), 'troca obrigatória não pode ser cancelada')
        comparar('troca-senha', pg)
        pg.fill('#contaAtual', os.environ.get('SCOACI_SENHA', '1234'))
        nova = os.environ.get('SCOACI_SENHA_NOVA', 'Arquivo-Visual-2026')
        pg.fill('#contaNova', nova); pg.fill('#contaConfirma', nova)
        pg.click('#contaSalvar'); pg.wait_for_timeout(1500)
        if pg.is_visible('#modalPadrao'): pg.evaluate('Modal.fechar(true)')
        pg.wait_for_timeout(2500)
        checar(not pg.is_visible('#modalConta'), 'troca de senha libera o sistema')
    if pg.is_visible('#modalPadrao'): pg.evaluate('Modal.fechar(true)')
    for tela in TELAS:
        pg.evaluate(f"navegarPara('{tela}')"); pg.wait_for_timeout(1200)
        if pg.is_visible('#modalPadrao'): pg.evaluate('Modal.fechar(true)'); pg.wait_for_timeout(200)
        checar(pg.is_visible(f'#view-{tela}'), f'tela {tela} visível')
        comparar(f'tela-{tela}', pg)

    print('4. Saída')
    pg.evaluate('Auth.encerrarLocal()'); pg.wait_for_timeout(1500)
    checar(not pg.url.rstrip('/').endswith('/app'), 'sair volta para a entrada pública')
    r = ctx.request.get(BASE + '/app', max_redirects=0)
    checar(r.status == 302, 'após sair, /app fica bloqueado')

    relevantes = [e for e in erros if erro_relevante(e)]
    checar(not relevantes, 'sem erros de JavaScript' + ('' if not relevantes else ': ' + '; '.join(relevantes[:3])))
    nav.close()

print(f'\n{"APROVADO" if not falhas else "REPROVADO"} — {len(falhas)} falha(s)')
sys.exit(1 if falhas else 0)
