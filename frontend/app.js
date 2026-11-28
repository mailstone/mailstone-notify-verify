// MailStone Notify Verify — the page. Three steps (drop, verify, read), one
// card per step, plain sentences; the technical panels (.advanced-only)
// appear with body.advanced. All the work is done in Go (window.go.main.App):
// this file asks, waits and shows.
'use strict';

const Go = () => window.go.main.App;
const $ = (id) => document.getElementById(id);
const esc = (s) => String(s === null || s === undefined ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const SOURCE_URL = 'https://github.com/mailstone/mailstone-notify-verify';

const state = { info: null, settings: {}, opened: null, outcome: null, synth: null, line: null, dossier: null, preview: null, stats: null, hits: null, timeline: null, busy: false, view: 'verify' };
const journal = [];
let logLines = [];

// ------------------------------------------------------------- formatting

function locale() { return currentLang === 'fr' ? 'fr-FR' : 'en-GB'; }
function fmtDate(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (isNaN(d)) return iso;
    return d.toLocaleString(locale(), { dateStyle: 'medium', timeStyle: 'medium' });
}
function fmtUTC(iso) {
    const d = new Date(iso);
    return isNaN(d) ? '' : d.toISOString().replace('T', ' ').replace(/\.\d+Z$/, ' UTC');
}
function fmtNum(n) { return Number(n || 0).toLocaleString(locale()); }
function fmtBytes(n) {
    const u = currentLang === 'fr' ? ['o', 'Ko', 'Mo', 'Go'] : ['B', 'KB', 'MB', 'GB'];
    let v = Number(n || 0), i = 0;
    while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
    return (i === 0 ? v : v.toFixed(1)) + ' ' + u[i];
}
function fmtDuration(ms) { return ms < 1000 ? ms + ' ms' : (ms / 1000).toFixed(1) + ' s'; }
function short(h, n) { n = n || 16; return h && h.length > n ? h.slice(0, n) + '…' : (h || ''); }
function statusLabel(s) {
    const fr = { delivered: 'Acheminé', mailbox_not_found: 'Adresse inconnue', mailbox_full: 'Boîte pleine', dropped: 'Refusé par le serveur du destinataire', spam: 'Classé indésirable', blocklisted: 'Bloqué : adresse déjà en échec', relay_refused: 'Refusé par le relais', expired: 'Non remis dans le délai', no_answer: 'Sans réponse du serveur' };
    const en = { delivered: 'Delivered', mailbox_not_found: 'Unknown address', mailbox_full: 'Mailbox full', dropped: 'Refused by the recipient\'s server', spam: 'Classified as spam', blocklisted: 'Blocked: address already failing', relay_refused: 'Refused by the relay', expired: 'Not delivered in time', no_answer: 'No answer from the server' };
    const m = currentLang === 'fr' ? fr : en;
    return m[s] || s || '—';
}

// ----------------------------------------------------------------- toast

let toastTimer = null;
function toast(msg, opts) {
    opts = opts || {};
    if (!msg) return;
    const el = $('toast');
    el.innerHTML = '';
    el.classList.toggle('error', !!opts.error);
    const text = document.createElement('span');
    text.textContent = msg;
    el.appendChild(text);
    if (opts.path) {
        const b = document.createElement('button');
        b.textContent = t('common.openFolder');
        b.onclick = () => { Go().RevealInFolder(opts.path).catch((e) => toast(errorText(e), { error: true })); };
        el.appendChild(b);
    }
    el.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { el.hidden = true; }, opts.ms || (opts.path ? 9000 : 5000));
}
function fail(e, action) {
    if (errorCode(e) === 'E_CANCELLED') return;
    const msg = errorText(e);
    toast(msg, { error: true });
    journalAdd('error', (action ? action + ' · ' : '') + msg, false);
}

// --------------------------------------------------------------- journal

function journalAdd(action, detail, ok) {
    journal.push({ time: new Date().toISOString(), action, detail, ok });
    renderJournal();
}
function renderJournal() {
    const tbl = $('journal-table');
    if (!journal.length) { tbl.innerHTML = `<tbody><tr><td class="muted">${esc(t('journal.empty'))}</td></tr></tbody>`; return; }
    let h = `<thead><tr><th>${esc(t('journal.col.time'))}</th><th>${esc(t('journal.col.action'))}</th><th>${esc(t('journal.col.detail'))}</th></tr></thead><tbody>`;
    journal.slice().reverse().forEach((j) => {
        h += `<tr><td class="mono">${esc(fmtDate(j.time))}</td><td class="${j.ok === false ? 'ko' : j.ok === true ? 'ok' : ''}">${esc(t('journal.a.' + j.action))}</td><td>${esc(j.detail)}</td></tr>`;
    });
    $('journal-table').innerHTML = h + '</tbody>';
}
function journalText() {
    const head = `MailStone Notify Verify ${state.info ? state.info.version : ''} · ${fmtDate(new Date().toISOString())}\n${state.opened ? state.opened.path : ''}\n\n`;
    return head + journal.map((j) => `${fmtUTC(j.time)}  ${t('journal.a.' + j.action)}  ${j.detail}`).join('\n') + '\n';
}
async function exportJournal(kind) {
    const content = kind === 'json' ? JSON.stringify({ tool: 'MailStone Notify Verify', version: state.info && state.info.version, bundle: state.opened && state.opened.path, entries: journal }, null, 2) : journalText();
    const name = 'msn-verify-journal-' + new Date().toISOString().replace(/[-:]/g, '').slice(0, 15) + '.' + kind;
    try {
        const p = await Go().SaveText(t('dialog.saveJournal'), name, t(kind === 'json' ? 'filter.json' : 'filter.txt'), '*.' + kind, content);
        toast(t('result.saved', { path: p }), { path: p });
    } catch (e) { fail(e, t('journal.exportTxt')); }
}

// ------------------------------------------------------------ navigation

function showView(name) {
    const tab = document.querySelector(`.tab[data-view=${name}]`);
    if (tab && tab.disabled) { toast(errorText('E_NOT_PROOF'), { error: true }); return; }
    state.view = name;
    document.querySelectorAll('.tab').forEach((b) => b.classList.toggle('active', b.dataset.view === name));
    document.querySelectorAll('.view').forEach((v) => { v.hidden = v.id !== 'view-' + name; });
    if (name === 'timeline') loadTimeline();
    $('tabs').scrollIntoView();
}
function setStep(n) {
    [1, 2, 3].forEach((i) => {
        const el = $('step-' + i);
        el.classList.toggle('active', i === n);
        el.classList.toggle('done', i < n);
    });
}
function setAdvanced(on) {
    document.body.classList.toggle('advanced', !!on);
    $('advanced-toggle').checked = !!on;
    $('verify-log').hidden = !on || !logLines.length;
    $('opened-files-details').open = !!on && !!state.opened;
}
function enableProofTabs(on) {
    document.querySelectorAll('.tab[data-view=lines], .tab[data-view=timeline]').forEach((b) => { b.disabled = !on; });
}

// ---------------------------------------------------------------- modal

function openModal(title, html) {
    $('modal-title').textContent = title;
    $('modal-body').innerHTML = html;
    $('modal').hidden = false;
}
function closeModal() { $('modal').hidden = true; }

// ------------------------------------------------------------- settings

async function saveSettings() {
    try { await Go().SaveSettings(state.settings); } catch (e) { fail(e, t('settings.title')); }
}
function openSettings() {
    const s = state.settings;
    openModal(t('settings.title'), `
        <div class="form-row"><label for="s-lang">${esc(t('settings.lang'))}</label>
            <select id="s-lang"><option value="">${esc(t('settings.langSystem'))}</option><option value="fr" ${s.lang === 'fr' ? 'selected' : ''}>Français</option><option value="en" ${s.lang === 'en' ? 'selected' : ''}>English</option></select></div>
        <div class="form-row"><label class="check"><input type="checkbox" id="s-stellar" ${s.stellar ? 'checked' : ''}> <span>${esc(t('settings.stellar'))}</span></label></div>
        <div class="form-row"><label for="s-horizon">${esc(t('settings.horizon'))}</label><input type="url" id="s-horizon" value="${esc(s.horizon || '')}" placeholder="https://horizon.stellar.org"><p class="hint">${esc(t('settings.horizonHint'))}</p></div>
        <div class="form-row"><label for="s-anchors">${esc(t('settings.anchors'))}</label><div class="form-inline"><input type="text" id="s-anchors" value="${esc(s.tsaAnchors || '')}"><button class="btn btn-secondary" id="s-anchors-pick">${esc(t('settings.choose'))}</button></div><p class="hint">${esc(t('settings.anchorsHint'))}</p></div>
        <div class="form-row"><label for="s-workdir">${esc(t('settings.workdir'))}</label><div class="form-inline"><input type="text" id="s-workdir" value="${esc(s.workDir || '')}"><button class="btn btn-secondary" id="s-workdir-pick">${esc(t('settings.choose'))}</button></div><p class="hint">${esc(t('settings.workdirHint'))} ${esc(state.info ? state.info.cacheDir : '')}</p></div>
        <div class="modal-actions"><button class="btn btn-secondary" id="s-cancel">${esc(t('common.cancel'))}</button><button class="btn btn-primary" id="s-save">${esc(t('settings.save'))}</button></div>`);
    $('s-cancel').onclick = closeModal;
    $('s-anchors-pick').onclick = async () => { try { const p = await Go().ChooseFile(t('dialog.pem'), t('filter.pem'), '*.pem'); if (p) $('s-anchors').value = p; } catch (e) { fail(e); } };
    $('s-workdir-pick').onclick = async () => { try { const p = await Go().ChooseFolder(t('dialog.workdir')); if (p) $('s-workdir').value = p; } catch (e) { fail(e); } };
    $('s-save').onclick = async () => {
        state.settings = { ...state.settings, lang: $('s-lang').value, stellar: $('s-stellar').checked, horizon: $('s-horizon').value.trim(), tsaAnchors: $('s-anchors').value.trim(), workDir: $('s-workdir').value.trim() };
        await saveSettings();
        $('stellar-toggle').checked = state.settings.stellar;
        applyLanguage(state.settings.lang || detectLanguage());
        closeModal();
        toast(t('settings.saved'));
    };
}

async function openAbout() {
    const i = state.info || {};
    let legal = { license: '', notices: '' }, formats = null;
    try { legal = await Go().GetLegal(); } catch (e) { /* shown without */ }
    try { formats = await Go().GetFormats(); } catch (e) { /* shown without */ }
    const formatsHtml = formats ? `<details><summary>${esc(t('adv.formats'))}</summary>
        <table class="table" style="margin-top:8px"><tbody>${(formats.leaves || []).map((f) => `<tr><td>${esc(t('adv.leaf.' + f.kind))}</td><td class="mono">${esc(f.prefix)}</td><td class="mono">${esc((f.fields || []).join(' '))}</td></tr>`).join('')}</tbody></table>
        <ul style="margin:10px 0 0 18px;font-size:13px">${Object.values(formats.rules || {}).map((x) => `<li>${esc(x)}</li>`).join('')}</ul></details>` : '';
    openModal(t('about.title'), `
        <div class="about">
            <dl>
                <dt>${esc(t('about.version'))}</dt><dd>MailStone Notify Verify ${esc(i.version)}</dd>
                <dt>${esc(t('about.system'))}</dt><dd>${esc(i.os)}</dd>
                <dt>${esc(t('about.exe'))}</dt><dd class="mono">${esc(i.exePath)}</dd>
                <dt>${esc(t('about.exeHash'))}</dt><dd class="mono">${esc(i.exeSha256)}<div class="hint">${esc(t('about.exeHint'))}</div></dd>
                <dt>${esc(t('about.network'))}</dt><dd>${esc(t('about.networkText'))}</dd>
                <dt>${esc(t('about.source'))}</dt><dd><a id="about-source">${esc(SOURCE_URL)}</a></dd>
            </dl>
            <details open><summary>${esc(t('about.limits'))}</summary><ul style="margin:8px 0 0 18px;font-size:13px">${[1, 2, 3, 4].map((i) => `<li>${esc(t('about.limits.' + i))}</li>`).join('')}</ul></details>
            <details><summary>${esc(t('about.license'))}</summary><pre>${esc(legal.license)}</pre></details>
            <details><summary>${esc(t('about.notices'))}</summary><pre>${esc(legal.notices)}</pre></details>
            ${formatsHtml}
        </div>`);
    $('about-source').onclick = () => window.runtime.BrowserOpenURL(SOURCE_URL);
}

// ---------------------------------------------------------------- opening

async function openPath(path) {
    if (!path || state.busy) return;
    state.busy = true;
    $('card-open').hidden = false;
    $('open-progress').hidden = false;
    $('open-progress').textContent = t('drop.opening');
    try {
        const o = await Go().OpenDeliverable(path);
        state.opened = o; state.outcome = null; state.synth = null; state.line = null; state.dossier = null; state.preview = null; state.stats = null; state.hits = null; state.timeline = null;
        logLines = [];
        journalAdd('open', `${o.path} · ${o.kind === 'preuve' ? t('opened.proof') : t('opened.synthesis')}${o.summary.Campaign ? ' · ' + o.summary.Campaign : ''}`, true);
        renderOpened();
        $('tokens-wrap').hidden = true; $('tokens-table').innerHTML = ''; $('tokens-summary').textContent = '';
        $('card-line').hidden = true;
        $('hits-table').innerHTML = ''; $('search-count').textContent = ''; $('search-input').value = '';
    } catch (e) { fail(e, t('journal.a.open')); }
    finally { state.busy = false; $('open-progress').hidden = true; }
}
function resetOpen() {
    state.opened = null; state.outcome = null; state.synth = null; state.line = null; state.hits = null; state.timeline = null;
    $('card-open').hidden = false; $('card-opened').hidden = true; $('card-verify').hidden = true; $('card-result').hidden = true;
    enableProofTabs(false);
    setStep(1);
    showView('verify');
}

function renderOpened() {
    const o = state.opened;
    if (!o) return;
    const isProof = o.kind === 'preuve';
    const s = o.summary;
    $('card-open').hidden = true; $('card-opened').hidden = false; $('card-verify').hidden = false;
    $('card-result').hidden = !(state.outcome || state.synth);
    $('opened-title').textContent = (isProof ? t('opened.proof') : t('opened.synthesis')) + (s.Campaign ? ' · ' + s.Campaign : '');
    const facts = [];
    if (isProof) {
        const op = s.Opening && s.Opening.facts ? s.Opening.facts : {};
        const cl = s.Closing && s.Closing.facts ? s.Closing.facts : null;
        facts.push([t('opened.campaign'), `<code>${esc(s.Campaign)}</code>`]);
        if (op.line_count) facts.push([t('opened.lines'), fmtNum(op.line_count)]);
        if (op.created_at) facts.push([t('opened.created'), esc(fmtDate(op.created_at))]);
        facts.push([t('opened.closed'), cl ? esc(fmtDate(cl.closed_at)) : `<span class="muted">${esc(t('opened.notClosed'))}</span>`]);
        const by = s.TreesByStage || {};
        facts.push([t('opened.trees'), fmtNum(s.Trees) + (document.body.classList.contains('advanced') ? ` <span class="muted">(${Object.keys(by).map((k) => k + ' ' + by[k]).join(', ')})</span>` : '')]);
        facts.push([t('opened.messages'), esc(s.MessagesProvided ? t('opened.messagesYes') : t('opened.messagesNo'))]);
        if (s.Network) facts.push([t('opened.network'), esc(s.Network)]);
    } else {
        facts.push([t('opened.kind'), esc(t('opened.synthText'))]);
    }
    if (o.isZip) facts.push([t('opened.zip'), `<code>${esc(o.path)}</code><br><span class="muted">${esc(t('opened.zipSize', { size: fmtBytes(o.zipSize), hash: '' }))}</span><code>${esc(o.zipSha256)}</code>`]);
    facts.push([t('opened.dir'), `<code>${esc(o.dir)}</code>`]);
    $('opened-facts').innerHTML = facts.map(([k, v]) => `<dt>${esc(k)}</dt><dd>${v}</dd>`).join('');
    $('fingerprint-block').hidden = !o.isZip;
    $('guide-block').hidden = !(isProof && o.hasGuide);
    $('fingerprint-input').value = ''; $('fingerprint-result').textContent = ''; $('fingerprint-result').className = 'fingerprint-result';
    const files = o.files || [];
    $('opened-files-summary').textContent = t('opened.files', { n: fmtNum(files.length) });
    $('opened-files').innerHTML = `<thead><tr><th>${esc(t('common.name'))}</th><th>${esc(t('common.size'))}</th><th>${esc(t('common.sha256'))}</th></tr></thead><tbody>` +
        files.map((f) => `<tr><td>${esc(f.Name)}</td><td>${esc(fmtBytes(f.Size))}</td><td><code>${esc(f.SHA256)}</code></td></tr>`).join('') + '</tbody>';
    $('opened-files-details').open = document.body.classList.contains('advanced');
    $('verify-btn').textContent = isProof ? t('verify.bundle') : t('verify.synthesis');
    $('stellar-check').hidden = !isProof;
    enableProofTabs(isProof);
    setStep(state.outcome || state.synth ? 3 : 2);
}

function compareFingerprint() {
    const o = state.opened;
    const el = $('fingerprint-result');
    const v = $('fingerprint-input').value.toLowerCase().replace(/[^0-9a-f]/g, '');
    if (!o || !o.isZip || v.length < 64) { el.textContent = ''; el.className = 'fingerprint-result'; return; }
    const same = v === o.zipSha256;
    el.textContent = same ? t('fp.match') : t('fp.mismatch');
    el.className = 'fingerprint-result ' + (same ? 'ok' : 'ko');
    if (!el.dataset.logged || el.dataset.logged !== v) { el.dataset.logged = v; journalAdd('fp', `${short(v, 16)} · ${same ? t('fp.match') : t('fp.mismatch')}`, same); }
}

// ----------------------------------------------------------- verification

async function runVerify() {
    const o = state.opened;
    if (!o || state.busy) return;
    state.busy = true;
    $('verify-btn').disabled = true;
    $('verify-progress').hidden = false;
    $('verify-progress-text').textContent = t('verify.running');
    logLines = []; $('verify-log').textContent = ''; $('verify-log').hidden = !document.body.classList.contains('advanced');
    $('card-result').hidden = true;
    try {
        if (o.kind === 'preuve') {
            state.settings.stellar = $('stellar-toggle').checked;
            await saveSettings();
            const r = await Go().VerifyBundle();
            state.outcome = r; state.synth = null;
            journalAdd('verify', `${o.summary.Campaign} · ${r.ok ? t('result.ok.title') : t('result.ko.title')} · ${fmtDuration(r.durationMs)}`, r.ok);
            renderResult();
        } else {
            const r = await Go().VerifySynthesis();
            state.synth = r; state.outcome = null;
            journalAdd('synth', r.OK ? t('synth.ok.title') : t('synth.ko.title'), r.OK);
            renderSynth();
        }
        setStep(3);
        $('card-result').hidden = false;
        $('card-result').scrollIntoView({ behavior: 'smooth', block: 'start' });
    } catch (e) { fail(e, t('journal.a.verify')); }
    finally { state.busy = false; $('verify-btn').disabled = false; $('verify-progress').hidden = true; }
}

function verdictBand(prefix, ok, title, text) {
    const band = $(prefix);
    band.className = 'verdict' + (prefix === 'line-verdict' ? ' small' : '') + (ok === true ? ' ok' : ok === false ? ' ko' : '');
    $(prefix + '-icon').textContent = ok === true ? '✓' : ok === false ? '✗' : '·';
    $(prefix + '-title').textContent = title;
    $(prefix + '-text').textContent = text;
}
function checkItem(ok, title, text, adv) {
    return `<li class="${ok === true ? 'ok' : ok === false ? 'ko' : 'neutral'}"><span class="mark">${ok === true ? '✓' : ok === false ? '✗' : '–'}</span><div><div class="check-title">${esc(title)}</div><div class="check-text">${esc(text)}</div>${adv ? `<div class="check-adv advanced-only">${adv}</div>` : ''}</div></li>`;
}

function renderResult() {
    const r = state.outcome;
    if (!r) return;
    const rep = r.report || {};
    verdictBand('verdict', r.ok, r.ok ? t('result.ok.title') : t('result.ko.title'), (r.ok ? t('result.ok.text') : t('result.ko.text')) + ' ' + t('result.duration', { s: fmtDuration(r.durationMs) }));
    const items = [];
    if (rep.MessagesChecked) {
        const ok = rep.MessagesKO === 0 && rep.MessagesAbsent === 0;
        items.push(checkItem(ok, t('check.messages.title'), ok ? t('check.messages.ok', { n: fmtNum(rep.Messages) }) : t('check.messages.ko', { ko: fmtNum(rep.MessagesKO), absent: fmtNum(rep.MessagesAbsent) })));
    } else {
        items.push(checkItem(null, t('check.messages.title'), t('check.messages.absent')));
    }
    if (rep.ReceivedChecked) items.push(checkItem(rep.ReceivedOK, t('check.received.title'), rep.ReceivedOK ? t('check.received.ok') : t('check.received.ko')));
    const linesText = (rep.LinesKO === 0 ? t('check.lines.ok', { n: fmtNum(rep.Lines) }) : t('check.lines.ko', { ko: fmtNum(rep.LinesKO), n: fmtNum(rep.Lines) })) + (rep.Corrections ? ' ' + t('check.lines.corrections', { n: fmtNum(rep.Corrections) }) : '');
    items.push(checkItem(rep.LinesKO === 0, t('check.lines.title'), linesText));
    if (rep.ResultChecked) items.push(checkItem(rep.ResultOK, t('check.result.title'), rep.ResultOK ? t('check.result.ok', { n: fmtNum(rep.ResultRows) }) : t('check.result.ko')));
    else items.push(checkItem(null, t('check.result.title'), t('check.result.none')));
    items.push(checkItem(rep.TreesKO === 0, t('check.trees.title'), rep.TreesKO === 0 ? t('check.trees.ok', { n: fmtNum(rep.Trees) }) : t('check.trees.ko', { ko: fmtNum(rep.TreesKO), n: fmtNum(rep.Trees) })));
    items.push(checkItem(rep.TokensKO === 0, t('check.tokens.title'), rep.TokensKO === 0 ? t('check.tokens.ok', { n: fmtNum(rep.Tokens) }) : t('check.tokens.ko', { ko: fmtNum(rep.TokensKO), n: fmtNum(rep.Tokens) })));
    if (rep.Tokens > 0) items.push(checkItem(rep.TokenOrderOK, t('check.order.title'), rep.TokenOrderOK ? t('check.order.ok') : t('check.order.ko')));
    if (state.opened && state.opened.summary.Closing) items.push(checkItem(rep.ClosingOK, t('check.closing.title'), rep.ClosingOK ? t('check.closing.ok') : t('check.closing.ko')));
    else items.push(checkItem(null, t('check.closing.title'), t('check.closing.none')));
    if (rep.Seal && rep.Seal.Signed) {
        const when = rep.Seal.Timestamp && rep.Seal.Timestamp.GenTime ? fmtDate(rep.Seal.Timestamp.GenTime) : '—';
        items.push(checkItem(rep.SealOK, t('check.seal.title'), (rep.SealOK ? t('check.seal.ok', { signer: rep.Seal.Signer, date: when, n: fmtNum(rep.SealFiles) }) : t('check.seal.ko')) + ' ' + t('check.seal.limit'), esc((rep.Seal.Issuer || '') + (rep.Seal.NotBefore ? ' · ' + fmtDate(rep.Seal.NotBefore) + ' → ' + fmtDate(rep.Seal.NotAfter) : ''))));
    } else {
        items.push(checkItem(null, t('check.seal.title'), t('check.seal.none')));
    }
    if (r.stellar) items.push(checkItem(rep.StellarOK === rep.Stellar, t('check.stellar.title'), rep.StellarOK === rep.Stellar ? t('check.stellar.ok', { n: fmtNum(rep.Stellar) }) : t('check.stellar.ko', { ok: fmtNum(rep.StellarOK), n: fmtNum(rep.Stellar) }), esc(r.horizon || '')));
    else items.push(checkItem(null, t('check.stellar.title'), t('check.stellar.off')));
    $('checks').innerHTML = items.join('');
    const probs = rep.Problems || [];
    $('problems').hidden = !probs.length;
    $('problems-list').innerHTML = probs.map((p) => `<li>${esc(p)}</li>`).join('');
    $('save-pv').hidden = false;
    $('goto-lines').hidden = false;
    $('goto-timeline').hidden = false;
    $('synth-next').hidden = true;
    $('result-advanced').hidden = false;
    $('trees-block').hidden = false;
    loadStats();
    const trees = rep.TreeResults || [];
    $('trees-table').innerHTML = `<thead><tr><th>${esc(t('common.tree'))}</th><th>${esc(t('common.leaves'))}</th><th>${esc(t('common.root'))}</th><th>${esc(t('common.token'))}</th><th>${esc(t('common.date'))}</th><th>Stellar</th></tr></thead><tbody>` +
        trees.map((x) => `<tr><td>${esc(x.Name)}</td><td>${fmtNum(x.Leaves)}</td><td><code>${esc(short(x.Root, 20))}</code> <span class="${x.RootOK ? 'ok' : 'ko'}">${x.RootOK ? '✓' : '✗'}</span></td><td>${esc(x.TSAProvider)} <span class="${x.TokenOK ? 'ok' : 'ko'}">${x.TokenOK ? '✓' : '✗'}</span><div class="muted">${esc(x.TokenNote || '')}</div></td><td>${esc(x.TSATime || '')}</td><td><code>${esc(short(x.StellarTx, 16))}</code><div class="muted">${esc(x.StellarNote || '')}</div></td></tr>`).join('') + '</tbody>';
    $('result-summary').textContent = (r.summary || []).join('\n') + ((rep.Notes || []).length ? '\n' + rep.Notes.map((n) => '  · ' + n).join('\n') : '');
    $('result-command').textContent = `${r.command}\n${t('adv.started')} ${fmtUTC(r.started)} · ${t('adv.finished')} ${fmtUTC(r.finished)}`;
}

function renderSynth() {
    const r = state.synth;
    if (!r) return;
    verdictBand('verdict', r.OK, r.OK ? t('synth.ok.title') : t('synth.ko.title'), r.OK ? t('synth.ok.text') : t('synth.ko.text'));
    const items = [];
    if (r.Seal && r.Seal.Signed) {
        const when = r.Seal.Timestamp && r.Seal.Timestamp.GenTime ? fmtDate(r.Seal.Timestamp.GenTime) : '—';
        const sealOK = r.Seal.SignatureOK && r.Seal.CoversWhole && (!r.Seal.Timestamp || r.Seal.TimestampOK);
        const files = r.Files || [];
        const present = files.filter((f) => f.Present).length;
        items.push(checkItem(sealOK, t('check.seal.title'), sealOK ? t('synth.sealOk', { signer: r.Seal.Signer, date: when, present: fmtNum(present), n: fmtNum(files.length) }) : t('check.seal.ko'), esc(r.Seal.Issuer || '')));
    } else {
        items.push(checkItem(false, t('check.seal.title'), t('check.seal.none')));
    }
    (r.Files || []).slice().sort((a, b) => (b.Present - a.Present) || a.Name.localeCompare(b.Name)).forEach((f) => {
        items.push(checkItem(f.Present ? f.OK : null, f.Name, f.Present ? (f.OK ? t('synth.fileOk') : t('synth.fileKo')) : t('synth.fileAbsent'), f.Present ? `<code>${esc(f.Actual)}</code>` : ''));
    });
    $('checks').innerHTML = items.join('');
    const probs = r.Problems || [];
    $('problems').hidden = !probs.length;
    $('problems-list').innerHTML = probs.map((p) => `<li>${esc(p)}</li>`).join('');
    $('save-pv').hidden = true;
    $('goto-lines').hidden = true;
    $('goto-timeline').hidden = true;
    $('synth-next').hidden = false;
    $('stats-block').hidden = true;
    $('result-advanced').hidden = false;
    $('trees-block').hidden = true;
    $('trees-table').innerHTML = '';
    $('result-summary').textContent = (r.Summary || []).join('\n') + '\n' + t('synth.noPV');
    $('result-command').textContent = state.opened ? `msn-verify bundle "${state.opened.path}"` : '';
}

async function savePV() {
    try {
        const p = await Go().SaveProcesVerbal(t('dialog.savePV'), t('filter.pdf'));
        journalAdd('savePV', p, true);
        toast(t('result.saved', { path: p }), { path: p });
    } catch (e) { fail(e, t('journal.a.savePV')); }
}

// ------------------------------------------------------------------ lines

async function doSearch() {
    const q = $('search-input').value.trim();
    if (!q) return;
    if (!state.opened || state.opened.kind !== 'preuve') { toast(errorText(state.opened ? 'E_NOT_PROOF' : 'E_NO_WORKSPACE'), { error: true }); return; }
    try {
        const r = await Go().FindLines(q, 200);
        state.hits = r;
        renderHits();
    } catch (e) { fail(e, t('lines.search')); }
}
function renderHits() {
    const r = state.hits;
    const tbl = $('hits-table');
    if (!r) { tbl.innerHTML = ''; $('search-count').textContent = ''; return; }
    const hits = r.hits || [];
    $('search-count').textContent = hits.length ? t('lines.count', { shown: fmtNum(hits.length), total: fmtNum(r.total) }) : t('lines.none');
    const q = $('search-input').value.trim();
    const mark = (v) => {
        const text = String(v || '');
        if (!q) return esc(text);
        const i = text.toLowerCase().indexOf(q.toLowerCase());
        if (i < 0) return esc(text);
        return esc(text.slice(0, i)) + '<mark>' + esc(text.slice(i, i + q.length)) + '</mark>' + esc(text.slice(i + q.length));
    };
    tbl.innerHTML = hits.length ? `<thead><tr><th>${esc(t('lines.col.id'))}</th><th>${esc(t('lines.col.recipient'))}</th><th>${esc(t('lines.col.status'))}</th><th>${esc(t('lines.col.match'))}</th></tr></thead><tbody>` +
        hits.map((h) => `<tr data-id="${esc(h.MsID)}"><td class="mono">${esc(h.MsID)}</td><td>${mark(h.Recipient)}</td><td>${esc(h.Status)}</td><td><span class="muted">${esc(h.Field)}</span> · ${mark(h.Value)}</td></tr>`).join('') + '</tbody>' : '';
    tbl.querySelectorAll('tbody tr').forEach((tr) => { tr.onclick = () => verifyLine(tr.dataset.id); });
}

async function verifyLine(id) {
    if (!id || state.busy) return;
    state.busy = true;
    try {
        const r = await Go().VerifyLine(id);
        state.line = r;
        journalAdd('line', `${id} · ${r.ok ? t('lines.ok.title') : t('lines.ko.title')}`, r.ok);
        try { state.dossier = await Go().LineDossier(id); } catch (e) { state.dossier = null; }
        state.preview = null;
        if (r.message && r.message.Provided && r.message.Composed) { try { state.preview = await Go().MessagePreview(id); } catch (e) { state.preview = null; } }
        renderLine();
        $('card-line').hidden = false;
        $('card-line').scrollIntoView({ behavior: 'smooth', block: 'start' });
    } catch (e) { fail(e, t('journal.a.line')); }
    finally { state.busy = false; }
}
function leafKind(title) {
    const s = (title || '').toLowerCase();
    if (s.includes('mission')) return 'emission';
    if (s.includes('corrective')) return 'correction';
    return 'delivery';
}
function renderLine() {
    const r = state.line;
    if (!r) return;
    const row = r.row || {};
    $('line-title').textContent = `${r.msId}${row.recipient_email ? ' · ' + row.recipient_email : ''}`;
    $('line-duration').textContent = t('result.duration', { s: fmtDuration(r.durationMs) });
    verdictBand('line-verdict', r.ok, r.ok ? t('lines.ok.title') : t('lines.ko.title'), r.ok ? t('lines.ok.text') : t('lines.ko.text'));
    const items = [];
    const m = r.message || {};
    if (!m.Composed) items.push(checkItem(null, t('line.message.title'), t('line.message.none')));
    else if (!m.Provided) items.push(checkItem(null, t('line.message.title'), t('line.message.notProvided'), `<code>${esc(m.Expected)}</code>`));
    else items.push(checkItem(m.OK, t('line.message.title'), m.OK ? t('line.message.ok', { size: fmtBytes(m.Size) }) : t('line.message.ko') + ' ' + (m.Problems || []).join(' · '), `<code>${esc(m.SHA256)}</code>` + ((m.Pieces || []).length ? '<br>' + m.Pieces.map((p) => esc(p.Name) + ' (' + fmtBytes(p.Size) + ')').join(', ') : '')));
    const stellarAsked = !!(state.settings && state.settings.stellar);
    (r.leaves || []).forEach((l) => {
        const kind = leafKind(l.Title);
        const f = l.Facts || {};
        const ok = !!(l.HashOK && l.PathOK && l.TSAOK && (!stellarAsked || !l.Stellar || (l.StellarOK || '').startsWith('confirm')));
        let text;
        if (kind === 'emission') text = t('line.emission.text', { date: fmtDate(f.submitted_at) });
        else if (kind === 'correction') text = t('line.correction.text', { status: statusLabel(f.delivery_status), date: fmtDate(f.delivered_at) });
        else text = t('line.delivery.text', { status: statusLabel(f.delivery_status) + (f.smtp_code ? ' (' + f.smtp_code + ')' : ''), date: fmtDate(f.delivered_at) });
        if (!ok) text += ' ' + t('line.leaf.ko');
        const adv = `${esc(t('leaf.tree'))} ${esc(l.Tree)} · ${esc(t('leaf.index'))} ${l.Index} · ${esc(t('leaf.tsa'))} ${esc(l.TSATime || '—')} · ${esc(t('leaf.serial'))} ${esc(l.TSASerial || '—')}`;
        items.push(checkItem(ok, t('line.' + kind + '.title'), text, adv));
    });
    $('line-checks').innerHTML = items.join('');
    $('save-eml').disabled = !(m.Provided && m.Composed && m.OK);
    renderDossier();
    renderPreview();
    const keys = Object.keys(row).filter((k) => row[k] !== '').sort();
    $('line-row').innerHTML = '<tbody>' + keys.map((k) => `<tr><td>${esc(k)}</td><td class="mono">${esc(row[k])}</td></tr>`).join('') + '</tbody>';
    $('line-trace').textContent = (r.trace || []).join('\n');
    $('line-command').textContent = r.command || '';
}
function leafBlockFallback(l) {
    return `
        <div class="leaf"><h4>${esc(l.Title)}</h4><dl>
            <dt>${esc(t('leaf.hash'))}</dt><dd><code>${esc(l.Hash)}</code> <span class="${l.HashOK ? 'ok' : 'ko'}">${l.HashOK ? '✓' : '✗'}</span></dd>
            <dt>${esc(t('leaf.tree'))}</dt><dd>${esc(l.Tree)} · ${esc(t('leaf.index'))} ${l.Index}</dd>
            <dt>${esc(t('leaf.root'))}</dt><dd><code>${esc(l.Root)}</code> · ${esc(t('leaf.pathN', { n: (l.Path || []).length }))} <span class="${l.PathOK ? 'ok' : 'ko'}">${l.PathOK ? '✓' : '✗'}</span></dd>
            <dt>${esc(t('leaf.tsa'))}</dt><dd>${esc(l.TSATime || '—')} · ${esc(t('leaf.serial'))} ${esc(l.TSASerial || '—')} · ${esc(l.TSASign || '')} <span class="${l.TSAOK ? 'ok' : 'ko'}">${l.TSAOK ? '✓' : '✗'}</span></dd>
            ${l.Stellar ? `<dt>${esc(t('leaf.stellar'))}</dt><dd><code>${esc(l.Stellar)}</code> · ${esc(t('leaf.ledger', { n: l.Ledger }))} · ${esc(l.StellarOK || '')}</dd>` : ''}
        </dl></div>`;
}

async function copyText(text) {
    try {
        if (window.runtime && window.runtime.ClipboardSetText) await window.runtime.ClipboardSetText(text);
        else await navigator.clipboard.writeText(text);
        toast(t('adv.copied'));
    } catch (e) { fail(e, t('adv.copyJson')); }
}

// renderDossier draws the technical dossier of the line: one block per leaf
// with the exact hashed text, the tree, the path, the link leaf, the token
// and the anchor, each with its JSON and the block for MailStone Verifier.
function renderDossier() {
    const r = state.line, d = state.dossier;
    if (!r) return;
    if (!d) {
        $('line-dossier').innerHTML = '';
        $('line-leaves').innerHTML = (r.leaves || []).map(leafBlockFallback).join('');
        return;
    }
    const m = d.message || {};
    $('line-dossier').innerHTML = `<dl class="facts">
        <dt>${esc(t('line.message.title'))}</dt><dd><code>${esc(m.hash || '—')}</code>${m.rebuilt ? ` · ${esc(m.source)} · ${esc(fmtBytes(m.size))} <span class="${m.ok ? 'ok' : 'ko'}">${m.ok ? '✓' : '✗'}</span>` : ''}</dd>
        ${d.guide ? `<dt>GUIDE-TECHNIQUE.md</dt><dd><a class="link" id="dossier-guide">${esc(t('adv.openGuide'))}</a></dd>` : ''}
    </dl>`;
    const g = $('dossier-guide');
    if (g) g.onclick = () => Go().OpenGuide().catch((e) => fail(e, t('adv.openGuide')));
    const ok = (b) => `<span class="${b ? 'ok' : 'ko'}">${b ? '✓' : '✗'}</span>`;
    $('line-leaves').innerHTML = (d.leaves || []).map((l, i) => {
        const tok = l.token, st = l.stellar, lk = l.link;
        return `
        <div class="leaf" data-i="${i}"><h4>${esc(t('adv.leaf.' + l.kind))} · ${esc(l.tree)} · ${esc(t('leaf.index'))} ${l.index} / ${fmtNum(l.leafCount)}</h4>
            <div class="muted">${esc(t('adv.preimage'))}</div>
            <pre>${esc(l.preimage)}</pre>
            <dl>
                <dt>${esc(t('leaf.hash'))}</dt><dd><code>${esc(l.hash)}</code> · ${esc(t('leaf.recomputed'))} ${ok(l.hashOk)}</dd>
                <dt>${esc(t('leaf.root'))}</dt><dd><code>${esc(l.root)}</code> · ${esc(t('leaf.pathN', { n: (l.path || []).length }))} ${ok(l.pathOk)}</dd>
                ${tok ? `<dt>${esc(t('leaf.tsa'))}</dt><dd>${esc(tok.time || '—')} · ${esc(t('leaf.serial'))} ${esc(tok.serial || '—')} · ${esc(tok.signer || '')} · ${esc(tok.anchor || '')} ${ok(tok.coversRoot && tok.signatureOk && tok.chainOk)}${tok.error ? ` · <span class="ko">${esc(tok.error)}</span>` : ''}</dd>` : ''}
                ${st ? `<dt>${esc(t('leaf.stellar'))}</dt><dd>${esc(st.network)} · <code>${esc(st.tx)}</code> · ${esc(t('leaf.ledger', { n: st.ledger }))} · memo = ${esc(t('leaf.root')).toLowerCase()}</dd>` : ''}
                ${l.error ? `<dt>!</dt><dd class="ko">${esc(l.error)}</dd>` : ''}
            </dl>
            ${lk ? `<details><summary>${esc(t('adv.linkLeaf'))}</summary><pre>${esc(lk.preimage)}</pre><div class="mono">${esc(lk.hash)}</div></details>` : ''}
            <details><summary>${esc(t('leaf.path'))}</summary><pre>${esc((l.path || []).map((p, k) => `${k}  ${p.position.padEnd(5)}  ${p.hash}`).join('\n') || '—')}</pre></details>
            ${tok && tok.base64 ? `<details><summary>${esc(tok.file)} (base64)</summary><pre>${esc(tok.base64)}</pre></details>` : ''}
            <details><summary>JSON</summary><pre>${esc(JSON.stringify(l, null, 2))}</pre></details>
            <div class="leaf-actions">
                <button class="btn btn-secondary" data-copy-leaf="${i}">${esc(t('adv.copyJson'))}</button>
                <button class="btn btn-secondary" data-copy-verifier="${i}" title="${esc(t('adv.copyVerifierHint'))}">${esc(t('adv.copyVerifier'))}</button>
            </div>
        </div>`;
    }).join('');
    $('line-leaves').querySelectorAll('[data-copy-leaf]').forEach((b) => { b.onclick = () => copyText(JSON.stringify(d.leaves[Number(b.dataset.copyLeaf)], null, 2)); });
    $('line-leaves').querySelectorAll('[data-copy-verifier]').forEach((b) => { b.onclick = () => copyText(JSON.stringify(d.leaves[Number(b.dataset.copyVerifier)].verifier, null, 2)); });
}

async function saveDossier() {
    if (!state.line) return;
    try { const p = await Go().SaveLineDossier(state.line.msId, t('dialog.saveJson'), t('filter.json')); journalAdd('saveJson', p, true); toast(t('result.saved', { path: p }), { path: p }); }
    catch (e) { fail(e, t('journal.a.saveJson')); }
}
async function exportTrees() {
    try { const p = await Go().SaveTreesExport(t('dialog.saveTrees'), t('filter.json')); journalAdd('saveTrees', p, true); toast(t('result.saved', { path: p }), { path: p }); }
    catch (e) { fail(e, t('journal.a.saveTrees')); }
}

// checkToken reads a timestamp token file and shows what it says.
async function checkToken() {
    try {
        const path = await Go().ChooseFile(t('dialog.token'), t('filter.tsr'), '*.tsr;*.tst;*');
        if (!path) return;
        const r = await Go().CheckToken(path, $('token-expected').value.trim());
        const ok = (b) => `<span class="${b ? 'ok' : 'ko'}">${b ? '✓' : '✗'}</span>`;
        const rows = [
            [t('tool.token.file'), `<code>${esc(r.path)}</code> · ${esc(fmtBytes(r.size))} · <code>${esc(r.sha256)}</code>`],
            [t('tool.token.authority'), esc(r.signer || '—')],
            [t('tool.token.issuer'), esc(r.issuer || '—')],
            [t('tool.token.time'), `${esc(fmtDate(r.time))} <span class="muted">${esc(fmtUTC(r.time))}</span>`],
            [t('leaf.serial'), esc(r.serial || '—')],
            [t('tool.token.imprint'), `<code>${esc(r.imprint)}</code> <span class="muted">${esc(r.hashAlgo || '')}</span>`],
            [t('tool.token.covers'), r.expectedHash ? ok(r.coversExpected) : `<span class="muted">${esc(t('tool.token.notGiven'))}</span>`],
            [t('tool.token.signature'), `${ok(r.signatureOk)} ${esc(r.signatureNote || '')}`],
            [t('tool.token.chain'), `${ok(r.chainOk)} ${esc(r.chainNote || '')}${r.anchor ? ' · ' + esc(r.anchor) : ''}`],
        ];
        $('token-result').innerHTML = rows.map(([k, v]) => `<dt>${esc(k)}</dt><dd>${v}</dd>`).join('');
        $('token-result').hidden = false;
        const good = r.signatureOk && r.chainOk && (!r.expectedHash || r.coversExpected);
        journalAdd('token', `${path} · ${r.signer || '?'} · ${fmtUTC(r.time)} · ${good ? t('common.ok') : t('common.ko')}`, good);
    } catch (e) { fail(e, t('tool.token.title')); }
}

// ---- statuses, original file, message preview

async function loadStats() {
    try { state.stats = await Go().Stats(); } catch (e) { state.stats = null; }
    renderStats();
}
function renderStats() {
    const st = state.stats;
    $('stats-block').hidden = !st;
    if (!st) return;
    const pct = (n) => st.total ? ' · ' + (100 * n / st.total).toFixed(1).replace('.', currentLang === 'fr' ? ',' : '.') + ' %' : '';
    $('stats-tiles').innerHTML = `
        <div class="tile"><div class="tile-n">${fmtNum(st.total)}</div><div class="tile-l">${esc(t('stats.total'))}</div></div>
        <div class="tile ok"><div class="tile-n">${fmtNum(st.delivered)}</div><div class="tile-l">${esc(t('stats.delivered'))}${esc(pct(st.delivered))}</div></div>
        <div class="tile ${st.notDelivered ? 'ko' : ''}"><div class="tile-n">${fmtNum(st.notDelivered)}</div><div class="tile-l">${esc(t('stats.notDelivered'))}${esc(pct(st.notDelivered))}</div></div>`;
    $('stats-status').innerHTML = `<thead><tr><th>${esc(t('stats.byStatus'))}</th><th>${esc(t('stats.total'))}</th></tr></thead><tbody>` +
        (st.byStatus || []).map((x) => `<tr><td>${esc(x.status || '—')}</td><td>${fmtNum(x.count)}</td></tr>`).join('') + '</tbody>';
    const dom = (st.byDomain || []).slice(0, 12);
    $('stats-domain').innerHTML = `<thead><tr><th>${esc(t('stats.byDomain'))}</th><th>${esc(t('stats.delivered'))} / ${esc(t('stats.total'))}</th></tr></thead><tbody>` +
        dom.map((x) => `<tr><td>${esc(x.domain)}</td><td>${fmtNum(x.delivered)} / ${fmtNum(x.count)}</td></tr>`).join('') + '</tbody>';
    $('export-notdelivered').disabled = !st.notDelivered;
}
async function exportNotDelivered() {
    try {
        const r = await Go().SaveNotDelivered(t('dialog.saveCsv'), t('filter.csv'));
        journalAdd('saveCsv', `${r.lines} · ${r.path}`, true);
        toast(t('stats.exported', { n: fmtNum(r.lines), path: r.path }), { path: r.path });
    } catch (e) { fail(e, t('journal.a.saveCsv')); }
}
function renderPreview() {
    const r = state.line, p = state.preview;
    const block = $('msg-block');
    if (!r || !p) { block.hidden = true; return; }
    block.hidden = false;
    const pieces = p.pieces || [];
    $('msg-pieces').innerHTML = pieces.length
        ? `<div class="muted">${esc(t('msg.pieces'))}</div><ul class="pieces">` + pieces.map((pc, i) => `<li><span class="grow">${esc(pc.Name)}${pc.Inline ? ` <span class="muted">(${esc(t('msg.inline'))})</span>` : ''} · ${esc(fmtBytes(pc.Size))}<span class="advanced-only" style="display:inline"> · <code>${esc(short(pc.SHA256, 16))}</code></span></span><button class="btn btn-secondary" data-piece="${i}">${esc(t('msg.savePiece'))}</button></li>`).join('') + '</ul>'
        : `<div class="muted">${esc(t('msg.noPieces'))}</div>`;
    $('msg-pieces').querySelectorAll('[data-piece]').forEach((b) => {
        b.onclick = async () => {
            const pc = pieces[Number(b.dataset.piece)];
            try { const path = await Go().SavePiece(r.msId, pc.SHA256, t('dialog.savePiece'), t('filter.any')); journalAdd('savePiece', path, true); toast(t('result.saved', { path }), { path }); }
            catch (e) { fail(e, t('journal.a.savePiece')); }
        };
    });
    const order = ['From', 'To', 'Subject', 'Date', 'Message-ID', 'X-MailStone-Id', 'X-MailStone-Campaign'];
    $('msg-headers').innerHTML = order.filter((k) => p.headers && p.headers[k]).map((k) => `<dt>${esc(k)}</dt><dd>${esc(p.headers[k])}</dd>`).join('');
    $('msg-text').textContent = p.text + (p.truncated ? '\n\n[' + t('msg.truncated') + ']' : '');
    $('msg-details').open = false;
}

// checkBundleTokens lists and verifies every token of the open archive.
async function checkBundleTokens() {
    if (!state.opened || state.opened.kind !== 'preuve') { toast(errorText(state.opened ? 'E_NOT_PROOF' : 'E_NO_WORKSPACE'), { error: true }); return; }
    const btn = $('tokens-check');
    btn.disabled = true;
    try {
        const toks = await Go().BundleTokens();
        const ok = (b) => `<span class="${b ? 'ok' : 'ko'}">${b ? '✓' : '✗'}</span>`;
        const nOK = toks.filter((x) => x.ok).length;
        $('tokens-summary').textContent = t('tool.tokens.summary', { ok: fmtNum(nOK), n: fmtNum(toks.length) });
        $('tokens-table').innerHTML = `<thead><tr><th>${esc(t('tool.tokens.col.tree'))}</th><th>${esc(t('tool.tokens.col.file'))}</th><th>${esc(t('tool.tokens.col.authority'))}</th><th>${esc(t('tool.tokens.col.time'))}</th><th>${esc(t('tool.tokens.col.root'))}</th><th>${esc(t('tool.tokens.col.signature'))}</th><th>${esc(t('tool.tokens.col.chain'))}</th></tr></thead><tbody>` +
            toks.map((x) => `<tr>
                <td>${x.tree ? esc(x.tree) : `<span class="muted">${esc(t('tool.tokens.stray'))}</span>`}</td>
                <td><code>${esc(x.file)}</code>${x.sha256Listed ? '' : ` <span class="ko">${esc(t('tool.tokens.hashDiffers'))}</span>`}</td>
                <td>${esc(x.signer || '—')}<div class="muted">${esc(x.serial ? '#' + x.serial : '')}</div></td>
                <td>${esc(x.time ? fmtDate(x.time) : '—')}<div class="muted">${esc(x.time ? fmtUTC(x.time) : '')}</div></td>
                <td>${x.tree ? ok(x.coversRoot) : '—'}</td>
                <td>${ok(x.signatureOk)}<div class="muted">${esc(x.signatureNote || '')}</div></td>
                <td>${ok(x.chainOk)}<div class="muted">${esc(x.anchor || x.chainNote || '')}</div></td>
            </tr>${x.error ? `<tr><td colspan="7" class="ko">${esc(x.error)}</td></tr>` : ''}`).join('') + '</tbody>';
        $('tokens-wrap').hidden = false;
        journalAdd('tokens', t('tool.tokens.summary', { ok: nOK, n: toks.length }), nOK === toks.length);
    } catch (e) { fail(e, t('tool.tokens.title')); }
    finally { btn.disabled = false; }
}

async function saveLinePDF() {
    try { const p = await Go().SaveLineDocument(t('dialog.saveLine'), t('filter.pdf')); journalAdd('saveLine', p, true); toast(t('result.saved', { path: p }), { path: p }); }
    catch (e) { fail(e, t('journal.a.saveLine')); }
}
async function saveEML() {
    try { const p = await Go().SaveMessage(t('dialog.saveEML'), t('filter.eml')); journalAdd('saveEML', p, true); toast(t('result.saved', { path: p }), { path: p }); }
    catch (e) { fail(e, t('journal.a.saveEML')); }
}

// --------------------------------------------------------------- timeline

async function loadTimeline() {
    const el = $('timeline');
    if (!state.opened || state.opened.kind !== 'preuve') { el.innerHTML = `<li class="muted">${esc(t('timeline.empty'))}</li>`; return; }
    try {
        if (!state.timeline) state.timeline = await Go().Timeline();
    } catch (e) { fail(e, t('tabs.timeline')); return; }
    const net = state.opened.summary.Network === 'testnet' ? 'testnet' : 'public';
    el.innerHTML = (state.timeline || []).map((it, i) => {
        let label;
        if (it.stage === 'open') label = t('timeline.open');
        else if (it.stage === 'close') label = t('timeline.close');
        else if (it.stage === 'emission') label = t('timeline.emission', { seq: it.seq, n: fmtNum(it.messages) });
        else label = t('timeline.delivery', { seq: it.seq, n: fmtNum(it.messages) });
        return `<li class="${esc(it.stage)}"><span class="tl-time">${esc(fmtDate(it.time))}</span><span class="tl-utc advanced-only" style="display:inline">${document.body.classList.contains('advanced') ? esc(fmtUTC(it.time)) : ''}</span><div class="tl-label">${esc(label)}</div>
            <div class="tl-adv advanced-only">${esc(it.name)} · ${esc(t('common.root'))} <code>${esc(short(it.root, 24))}</code> · ${esc(it.tsa)} ${esc(it.serial)}${it.stellar ? ` · <a data-tx="${esc(it.stellar)}" data-i="${i}">${esc(t('timeline.explorer'))}</a>` : ''}</div></li>`;
    }).join('');
    el.querySelectorAll('a[data-tx]').forEach((a) => { a.onclick = () => window.runtime.BrowserOpenURL(`https://stellar.expert/explorer/${net}/tx/${a.dataset.tx}`); });
}

// ------------------------------------------------------------------ init

function renderAll() {
    if (state.opened) renderOpened();
    if (state.outcome) renderResult();
    if (state.stats) renderStats();
    if (state.synth) renderSynth();
    if (state.hits) renderHits();
    if (state.line) renderLine();
    if (state.view === 'timeline') loadTimeline();
    renderJournal();
}

async function init() {
    try {
        state.info = await Go().GetAppInfo();
        state.settings = (await Go().GetSettings()) || {};
    } catch (e) { /* the page still works */ }
    applyLanguage(state.settings.lang || detectLanguage());
    $('version').textContent = state.info ? 'v' + state.info.version : '';
    setAdvanced(!!state.settings.advanced);
    $('stellar-toggle').checked = !!state.settings.stellar;
    renderJournal();

    document.querySelectorAll('.lang-button').forEach((b) => { b.onclick = async () => { state.settings.lang = b.dataset.lang; applyLanguage(b.dataset.lang); await saveSettings(); }; });
    $('advanced-toggle').onchange = async () => { state.settings.advanced = $('advanced-toggle').checked; setAdvanced(state.settings.advanced); renderAll(); await saveSettings(); };
    $('settings-btn').onclick = openSettings;
    $('about-btn').onclick = openAbout;
    $('modal-close').onclick = closeModal;
    $('modal').addEventListener('click', (e) => { if (e.target === $('modal')) closeModal(); });
    document.addEventListener('keydown', (e) => { if (e.key === 'Escape') closeModal(); });
    document.querySelectorAll('.tab').forEach((b) => { b.onclick = () => showView(b.dataset.view); });
    // The steps show where the reader is; clicking one goes to its card.
    const gotoStep = (n) => {
        showView('verify');
        if (n === 1) { ($('card-opened').hidden ? $('card-open') : $('card-opened')).scrollIntoView({ behavior: 'smooth', block: 'start' }); return; }
        if (!state.opened) { toast(errorText('E_NO_WORKSPACE'), { error: true }); return; }
        if (n === 2) { $('card-verify').scrollIntoView({ behavior: 'smooth', block: 'start' }); return; }
        if ($('card-result').hidden) { toast(errorText('E_NO_RESULT'), { error: true }); $('verify-btn').focus(); return; }
        $('card-result').scrollIntoView({ behavior: 'smooth', block: 'start' });
    };
    [1, 2, 3].forEach((n) => { const el = $('step-' + n); el.onclick = () => gotoStep(n); el.setAttribute('role', 'button'); el.tabIndex = 0; el.onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); gotoStep(n); } }; });

    const pickArchive = async () => { try { const p = await Go().ChooseArchive(t('dialog.archive'), t('filter.zip')); if (p) openPath(p); } catch (e) { fail(e); } };
    $('choose-archive').onclick = (e) => { e.stopPropagation(); pickArchive(); };
    $('choose-folder').onclick = async (e) => { e.stopPropagation(); try { const p = await Go().ChooseFolder(t('dialog.folder')); if (p) openPath(p); } catch (err) { fail(err); } };
    $('dropzone').onclick = pickArchive;
    $('dropzone').onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); pickArchive(); } };
    $('open-other').onclick = resetOpen;
    $('open-proof').onclick = pickArchive;
    $('fingerprint-input').oninput = compareFingerprint;
    $('verify-btn').onclick = runVerify;
    $('stellar-toggle').onchange = async () => { state.settings.stellar = $('stellar-toggle').checked; await saveSettings(); };
    $('save-pv').onclick = savePV;
    $('goto-lines').onclick = () => showView('lines');
    $('goto-timeline').onclick = () => showView('timeline');
    $('search-btn').onclick = doSearch;
    $('search-input').onkeydown = (e) => { if (e.key === 'Enter') doSearch(); };
    $('save-line-pdf').onclick = saveLinePDF;
    $('save-eml').onclick = saveEML;
    $('copy-dossier').onclick = () => { if (state.dossier) copyText(JSON.stringify(state.dossier, null, 2)); };
    $('save-dossier').onclick = saveDossier;
    $('export-trees').onclick = exportTrees;
    $('open-guide').onclick = () => Go().OpenGuide().catch((e) => fail(e, t('adv.openGuide')));
    $('token-choose').onclick = checkToken;
    $('tokens-check').onclick = checkBundleTokens;
    $('export-notdelivered').onclick = exportNotDelivered;
    $('export-journal-txt').onclick = () => exportJournal('txt');
    $('export-journal-json').onclick = () => exportJournal('json');
    document.addEventListener('languagechange', renderAll);

    // Drops: the web view must not navigate to the file; Go receives the paths.
    if (window.runtime) {
        try { window.runtime.OnFileDrop(() => {}, false); } catch (e) { /* older runtime */ }
        window.runtime.EventsOn('dropped', (paths) => { if (paths && paths.length) openPath(paths[0]); });
        window.runtime.EventsOn('progress', (e) => { if (e && e.Step === 'extract') { $('open-progress').hidden = false; $('open-progress').textContent = t('drop.progress', { done: fmtNum(e.Done), total: fmtNum(e.Total) }); } });
        window.runtime.EventsOn('log', (m) => { logLines.push(m); const el = $('verify-log'); el.textContent = logLines.slice(-400).join('\n'); el.scrollTop = el.scrollHeight; if (document.body.classList.contains('advanced')) el.hidden = false; });
    }
    const dz = $('dropzone');
    ['dragenter', 'dragover'].forEach((ev) => document.addEventListener(ev, (e) => { e.preventDefault(); dz.classList.add('over'); }));
    ['dragleave', 'drop'].forEach((ev) => document.addEventListener(ev, (e) => { e.preventDefault(); if (ev === 'drop' || !e.relatedTarget) dz.classList.remove('over'); }));

    document.body.classList.remove('booting');
    if (state.info && state.info.startupPath) openPath(state.info.startupPath);
}

document.addEventListener('DOMContentLoaded', init);
