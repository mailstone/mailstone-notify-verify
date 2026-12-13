// MailStone Notify Verify — the page. Three steps (drop, verify, read), one
// card per step, plain sentences; the technical panels (.advanced-only)
// appear with body.advanced. All the work is done in Go (window.go.main.App):
// this file asks, waits and shows.
'use strict';

const Go = () => window.go.main.App;
const $ = (id) => document.getElementById(id);
const esc = (s) => String(s === null || s === undefined ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const SOURCE_URL = 'https://github.com/mailstone/mailstone-notify-verify';

const state = { info: null, settings: {}, opened: null, outcome: null, synth: null, line: null, dossier: null, preview: null, stats: null, hits: null, timeline: null, busy: false, view: 'verify', checksum: { tape: [], expected: '' }, checksumOpen: false };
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
// isSMS says whether the open archive is the one of a campaign sent by SMS.
function isSMS() { return !!(state.opened && state.opened.summary && state.opened.summary.SMS); }
function statusLabel(s) {
    if (isSMS()) {
        const sfr = { delivered: 'Remis', undelivered: 'Non remis', expired: 'Non remis dans le délai', unknown: 'Sans statut de l\'opérateur', rejected: 'Refusé par le prestataire SMS', not_sent: 'Non envoyé' };
        const sen = { delivered: 'Delivered to the phone', undelivered: 'Not delivered', expired: 'Not delivered in time', unknown: 'No status from the operator', rejected: 'Refused by the SMS carrier', not_sent: 'Not sent' };
        return (currentLang === 'fr' ? sfr : sen)[s] || s || '—';
    }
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
function closeModal() { $('modal').hidden = true; state.checksumOpen = false; }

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
        <div class="form-row"><label for="s-groups">${esc(t('settings.groups'))}</label><div class="form-inline"><input type="text" id="s-groups" value="${esc(s.groupKeys || '')}"><button class="btn btn-secondary" id="s-groups-pick">${esc(t('settings.choose'))}</button></div><p class="hint">${esc(t('settings.groupsHint'))}</p></div>
        <div class="modal-actions"><button class="btn btn-secondary" id="s-cancel">${esc(t('common.cancel'))}</button><button class="btn btn-primary" id="s-save">${esc(t('settings.save'))}</button></div>`);
    $('s-cancel').onclick = closeModal;
    $('s-anchors-pick').onclick = async () => { try { const p = await Go().ChooseFile(t('dialog.pem'), t('filter.pem'), '*.pem'); if (p) $('s-anchors').value = p; } catch (e) { fail(e); } };
    $('s-groups-pick').onclick = async () => { try { const p = await Go().ChooseFile(t('dialog.groups'), t('filter.groups'), '*.pub;*.txt'); if (p) $('s-groups').value = p; } catch (e) { fail(e); } };
    $('s-save').onclick = async () => {
        state.settings = { ...state.settings, lang: $('s-lang').value, stellar: $('s-stellar').checked, horizon: $('s-horizon').value.trim(), tsaAnchors: $('s-anchors').value.trim(), groupKeys: $('s-groups').value.trim() };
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
    $('tokens-check').disabled = true;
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
        if (s.SMS) facts.push([t('opened.channel'), esc(t('opened.channelSMS'))]);
        else facts.push([t('opened.messages'), esc(s.MessagesProvided ? t('opened.messagesYes') : t('opened.messagesNo'))]);
        if (s.Network) facts.push([t('opened.network'), esc(s.Network)]);
    } else {
        facts.push([t('opened.kind'), esc(t('opened.synthText'))]);
    }
    if (o.isZip) facts.push([t('opened.zip'), `<code>${esc(o.path)}</code><br><span class="muted">${esc(t('opened.zipSize', { size: fmtBytes(o.zipSize), hash: '' }))}</span><code>${esc(o.zipSha256)}</code>`]);
    if (o.isZip) facts.push([t('opened.reading'), esc(t('opened.readInPlace'))]);
    else facts.push([t('opened.dir'), `<code>${esc(o.dir)}</code>`]);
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
    $('tokens-check').disabled = !isProof;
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

// The verification run again with the fingerprints of the issuer: the page
// comes back to their block, where the result shows, not to its top.
async function verifyFingerprints() {
    await runVerify();
    const box = $('attest-more');
    if (!box.hidden) requestAnimationFrame(() => box.scrollIntoView({ block: 'center' }));
}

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
// checkItem is one line of a verdict: adv is shown in the advanced mode
// only, extra in both.
function checkItem(ok, title, text, adv, extra) {
    return `<li class="${ok === true ? 'ok' : ok === false ? 'ko' : 'neutral'}"><span class="mark">${ok === true ? '✓' : ok === false ? '✗' : '–'}</span><div><div class="check-title">${esc(title)}</div><div class="check-text">${esc(text)}</div>${adv ? `<div class="check-adv advanced-only">${adv}</div>` : ''}${extra || ''}</div></li>`;
}

// What the reading journal says of the confirmation by SMS, when the campaign asked for one.
function smsText(c) {
    const e = c.ByEvent || {};
    const asked = e.sms_requested || 0, sent = e.sms_sent || 0, confirmed = e.sms_confirmed || 0, refused = (e.sms_refused || 0) + (e.sms_exhausted || 0), failed = e.sms_failed || 0;
    if (asked + sent + confirmed + refused + failed === 0) return '';
    return ' ' + t('check.codes.sms', { asked: fmtNum(asked), sent: fmtNum(sent), confirmed: fmtNum(confirmed), refused: fmtNum(refused), failed: fmtNum(failed) });
}

function renderResult() {
    const r = state.outcome;
    if (!r) return;
    const rep = r.report || {};
    verdictBand('verdict', r.ok, r.ok ? t('result.ok.title') : t('result.ko.title'), (r.ok ? t('result.ok.text') : t('result.ko.text')) + ' ' + t('result.duration', { s: fmtDuration(r.durationMs) }));
    const items = [];
    if (rep.SMS) {
        const ok = rep.Texts === rep.TextsOK;
        items.push(checkItem(ok, t('check.sms.title'), ok ? t('check.sms.ok', { n: fmtNum(rep.Texts) }) : t('check.sms.ko', { ko: fmtNum(rep.Texts - rep.TextsOK), n: fmtNum(rep.Texts) })));
    } else if (rep.MessagesChecked) {
        const ok = rep.MessagesKO === 0 && rep.MessagesAbsent === 0;
        items.push(checkItem(ok, t('check.messages.title'), ok ? t('check.messages.ok', { n: fmtNum(rep.Messages) }) : t('check.messages.ko', { ko: fmtNum(rep.MessagesKO), absent: fmtNum(rep.MessagesAbsent) })));
    } else {
        items.push(checkItem(null, t('check.messages.title'), t('check.messages.absent')));
    }
    if (rep.ReceivedChecked) items.push(checkItem(rep.ReceivedOK, t('check.received.title'), rep.ReceivedOK ? t(rep.SMS ? 'check.received.okSMS' : 'check.received.ok') : t('check.received.ko')));
    if (rep.OriginalSHA256) items.push(checkItem(null, t('check.original.title'), t('check.original.text'), '', `<div class="mono">${esc(rep.OriginalSHA256)}</div>`));
    const linesText = (rep.LinesKO === 0 ? t('check.lines.ok', { n: fmtNum(rep.Lines) }) : t('check.lines.ko', { ko: fmtNum(rep.LinesKO), n: fmtNum(rep.Lines) })) + (rep.Corrections ? ' ' + t('check.lines.corrections', { n: fmtNum(rep.Corrections) }) : '');
    items.push(checkItem(rep.LinesKO === 0, t('check.lines.title'), linesText));
    if (rep.Codes) items.push(checkItem(rep.Codes.OK, t('check.codes.title'), rep.Codes.OK ? t('check.codes.ok', { deposits: fmtNum(rep.Codes.Deposits), readings: fmtNum(rep.Codes.Readings), read: fmtNum(rep.Codes.LinksRead) }) + (rep.Codes.Renewals ? ' ' + t('check.codes.renewals', { n: fmtNum(rep.Codes.Renewals) }) : '') + (rep.Codes.Events ? ' ' + t('check.codes.events', { n: fmtNum(rep.Codes.Events) }) : '') + smsText(rep.Codes) : t('check.codes.ko')));
    if (rep.Codes && rep.Codes.Generated > 0) {
      const c = rep.Codes;
      const key = c.GroupKey ? `<div class="mono">${esc(c.GroupKey)}</div>` : '';
      if (c.GroupKey) {
        const text = !c.GroupKnown ? t('check.group.unknown') : c.GroupAdded ? t('check.group.added', { name: c.GroupName || '—' }) : t('check.group.builtin', { name: c.GroupName });
        items.push(checkItem(!c.GroupKnown ? false : c.GroupAdded ? null : true, t('check.group.title'), text + ' ' + t('check.attest.key'), '', key));
      }
    }
    if (rep.ResultChecked) items.push(checkItem(rep.ResultOK, t('check.result.title'), rep.ResultOK ? t('check.result.ok', { n: fmtNum(rep.ResultRows) }) : t('check.result.ko')));
    else items.push(checkItem(null, t('check.result.title'), t('check.result.none')));
    items.push(checkItem(rep.TreesKO === 0, t('check.trees.title'), rep.TreesKO === 0 ? t('check.trees.ok', { n: fmtNum(rep.Trees) }) : t('check.trees.ko', { ko: fmtNum(rep.TreesKO), n: fmtNum(rep.Trees) })));
    items.push(checkItem(rep.TokensKO === 0, t('check.tokens.title'), rep.TokensKO === 0 ? t('check.tokens.ok', { n: fmtNum(rep.Tokens) }) : tokensText(rep)));
    if (rep.Tokens > 0) items.push(checkItem(rep.TokenOrderOK, t('check.order.title'), rep.TokenOrderOK ? t('check.order.ok') : t('check.order.ko')));
    if (state.opened && state.opened.summary.Closing) items.push(checkItem(rep.ClosingOK, t('check.closing.title'), rep.ClosingOK ? t('check.closing.ok') : t('check.closing.ko')));
    else items.push(checkItem(null, t('check.closing.title'), t('check.closing.none')));
    if (rep.Seal && rep.Seal.Signed) {
        const when = rep.Seal.Timestamp && rep.Seal.Timestamp.GenTime ? fmtDate(rep.Seal.Timestamp.GenTime) : '—';
        items.push(checkItem(rep.SealOK, t('check.seal.title'), (rep.SealOK ? t('check.seal.ok', { signer: rep.Seal.Signer, date: when, n: fmtNum(rep.SealFiles) }) : t('check.seal.ko')) + ' ' + t('check.seal.limit'), esc((rep.Seal.Issuer || '') + (rep.Seal.NotBefore ? ' · ' + fmtDate(rep.Seal.NotBefore) + ' → ' + fmtDate(rep.Seal.NotAfter) : ''))));
    } else {
        items.push(checkItem(null, t('check.seal.title'), t('check.seal.none')));
    }
    if (r.stellar && !rep.Stellar) items.push(checkItem(null, t('check.stellar.title'), t('check.stellar.none'), esc(r.horizon || '')));
    else if (r.stellar) items.push(checkItem(rep.StellarOK === rep.Stellar, t('check.stellar.title'), rep.StellarOK === rep.Stellar ? t('check.stellar.ok', { n: fmtNum(rep.Stellar) }) : t('check.stellar.ko', { ok: fmtNum(rep.StellarOK), n: fmtNum(rep.Stellar) }), esc(r.horizon || '')));
    else items.push(checkItem(null, t('check.stellar.title'), t('check.stellar.off')));
    $('checks').innerHTML = items.join('');
    // The fingerprints of the issuer are not in the archive: their control is apart, below the list, with its own drop zone.
    const generated = !!(rep.Codes && rep.Codes.Generated > 0);
    $('attest-more').hidden = !generated;
    if (generated) {
        const c = rep.Codes;
        let line = '';
        if (c.AttestationsChecked) {
            const ok = c.Attestations === c.AttestationsOK && c.OK;
            const text = ok ? t('check.attest.ok', { n: fmtNum(c.AttestationsOK) }) + ' ' + (c.AttestationsMissing ? t('check.attest.missing', { n: fmtNum(c.AttestationsMissing) }) : t('check.attest.all')) : t('check.attest.ko');
            line = checkItem(ok, t('check.attest.title'), t('check.attest.file', { name: (c.AttestationNames || []).join(', ') }) + ' ' + text);
        }
        $('attest-title').textContent = t('attest.title');
        $('attest-result').innerHTML = line;
        $('attest-result').hidden = !line;
        $('attest-drop-title').textContent = t(c.AttestationsChecked ? 'attest.drop.again' : 'attest.drop.title');
        $('attest-text').textContent = t('attest.more.text', { n: fmtNum(c.Fingerprints) });
        $('attest-pick').textContent = t('attest.more.pick');
    }
    const probs = rep.Problems || [];
    $('problems').hidden = !probs.length;
    $('problems-explained').hidden = !rep.TokensUntrusted;
    $('problems-explained').textContent = rep.TokensUntrusted ? t('problems.untrusted', { signers: (rep.UntrustedSigners || []).join(', ') }) : '';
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
        hits.map((h) => `<tr data-id="${esc(h.MsID)}"><td class="mono">${esc(h.MsID)}</td><td>${mark(h.Recipient)}</td><td>${esc(h.Status)}${h.Link ? ' · ' + esc(t('lines.link.' + h.Link)) : ''}</td><td><span class="muted">${esc(h.Field)}</span> · ${mark(h.Value)}</td></tr>`).join('') + '</tbody>' : '';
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
// leafKind names the fact a verified leaf carries.
function leafKind(l) {
    return (l && l.Kind) || 'delivery';
}
// The events of the reading journal that turn an attempt down.
const REFUSALS = ['refused_consumed', 'refused_proof', 'locked', 'refused_expired', 'refused_revoked', 'sms_refused', 'sms_exhausted'];
function eventLabel(kind) {
    const key = 'link.event.' + kind;
    const s = t(key);
    return s === key ? t('link.event.unknown', { kind }) : s;
}
// linkItem says in one block whether the confidential link of the line was
// read, how many attempts were refused and whether it was renewed.
function linkItem(link) {
    const read = link.Reads > 0;
    const parts = [read ? (link.Reads > 1 ? t('link.read.many', { n: fmtNum(link.Reads), date: fmtDate(link.FirstRead) }) : t('link.read.text', { date: fmtDate(link.FirstRead) })) : t('link.unread.text')];
    if (link.Refused) parts.push(t('link.refused', { n: fmtNum(link.Refused) }));
    if (link.Renewals) parts.push(t('link.renewals', { n: fmtNum(link.Renewals) }));
    if (link.Revoked) parts.push(t('link.revoked'));
    parts.push(link.OK ? t('link.verified') : t('link.ko'));
    if (read) parts.push(t('link.limit'));
    return checkItem(link.OK, read ? t('link.read.title') : t('link.unread.title'), parts.join(' '), `${esc(t('link.journalKey'))} <code>${esc(link.JournalKey || '—')}</code>`);
}
function renderLine() {
    const r = state.line;
    if (!r) return;
    const row = r.row || {};
    const recipient = row.recipient_email || row.recipient_phone || '';
    $('line-title').textContent = `${r.msId}${recipient ? ' · ' + recipient : ''}`;
    $('line-duration').textContent = t('result.duration', { s: fmtDuration(r.durationMs) });
    verdictBand('line-verdict', r.ok, r.ok ? t('lines.ok.title') : t('lines.ko.title'), r.ok ? t('lines.ok.text') : t('lines.ko.text'));
    const items = [];
    const m = r.message || {};
    const sms = r.sms;
    if (sms) {
        if (!sms.Composed) items.push(checkItem(null, t('line.sms.title'), t('line.sms.none')));
        else items.push(checkItem(sms.OK, t('line.sms.title'), sms.OK ? t('line.sms.ok', { n: sms.Segments, sender: sms.Sender }) : t('line.sms.ko') + ' ' + (sms.Problems || []).join(' · '),
            `<code>${esc(sms.SHA256)}</code>`, `<div class="sms-text">${esc(sms.Text)}</div>`));
    } else if (!m.Composed) items.push(checkItem(null, t('line.message.title'), t('line.message.none')));
    else if (!m.Provided) items.push(checkItem(null, t('line.message.title'), t('line.message.notProvided'), `<code>${esc(m.Expected)}</code>`));
    else items.push(checkItem(m.OK, t('line.message.title'), m.OK ? t('line.message.ok', { size: fmtBytes(m.Size) }) : t('line.message.ko') + ' ' + (m.Problems || []).join(' · '), `<code>${esc(m.SHA256)}</code>` + ((m.Pieces || []).length ? '<br>' + m.Pieces.map((p) => esc(p.Name) + ' (' + fmtBytes(p.Size) + ')').join(', ') : '')));
    const stellarAsked = !!(state.settings && state.settings.stellar);
    let linkShown = false;
    (r.leaves || []).forEach((l, k) => {
        const kind = leafKind(l);
        const f = l.Facts || {};
        const ok = !!(l.HashOK && l.PathOK && l.TSAOK && (!l.Journal || l.JournalOK) && (!stellarAsked || !l.Stellar || (l.StellarOK || '').startsWith('confirm')));
        // The account of the confidential link comes before its facts.
        if (r.link && !linkShown && !['emission', 'delivery', 'correction'].includes(kind)) {
            linkShown = true;
            items.push(linkItem(r.link));
        }
        // The message of a renewed link comes before its emission.
        if (kind === 'renewal_emission' && r.link) {
            const nm = (r.link.Messages || []).find((x) => x.MsID === f.ms_id);
            if (nm && nm.Composed) items.push(nm.Provided
                ? checkItem(nm.OK, t('line.renewal_message.title'), nm.OK ? t('line.message.ok', { size: fmtBytes(nm.Size) }) : t('line.message.ko') + ' ' + (nm.Problems || []).join(' · '), `${esc(nm.MsID)} · <code>${esc(nm.SHA256)}</code>`)
                : checkItem(null, t('line.renewal_message.title'), t('line.message.notProvided'), `<code>${esc(nm.Expected)}</code>`));
        }
        let text, title = t('line.' + kind + '.title');
        if (sms && kind === 'emission') text = sms.Composed ? t('line.sms_emission.text', { date: fmtDate(f.submitted_at) }) : t('line.sms_emission.none');
        else if (sms && (kind === 'delivery' || kind === 'correction')) {
            title = t('line.sms_' + kind + '.title');
            const said = f.carrier_status ? ' (' + f.carrier_status + ')' : '';
            text = f.status_at ? t('line.sms_' + kind + '.text', { status: statusLabel(f.delivery_status) + said, date: fmtDate(f.status_at) })
                : t('line.sms_delivery.nodate', { status: statusLabel(f.delivery_status) + said });
        } else if (kind === 'emission' || kind === 'renewal_emission') text = t('line.emission.text', { date: fmtDate(f.submitted_at) });
        else if (kind === 'correction') text = t('line.correction.text', { status: statusLabel(f.delivery_status), date: fmtDate(f.delivered_at) });
        else if (kind === 'secret_deposit') text = t('line.secret_deposit.text', { date: fmtDate(f.deposited_at), content: t('link.content.' + f.content), n: f.max_reads, until: fmtDate(f.expires_at) });
        else if (kind === 'secret_renewal') text = t('line.secret_renewal.text', { n: f.renewal_no, date: fmtDate(f.requested_at) });
        else if (kind === 'secret_reading') {
            title = t('line.event.' + (f.event_kind === 'read' ? 'read' : REFUSALS.includes(f.event_kind) ? 'refused' : 'other') + '.title');
            text = t('line.event.text', { label: eventLabel(f.event_kind), date: fmtDate(f.event_at) });
            if (l.Journal && !l.JournalOK) text += ' ' + t('line.journal.ko');
        } else text = t('line.delivery.text', { status: statusLabel(f.delivery_status) + (f.smtp_code ? ' (' + f.smtp_code + ')' : ''), date: fmtDate(f.delivered_at) });
        if (l.Renewed && kind.startsWith('secret_')) title += ' ' + t('link.renewed');
        if (!(l.HashOK && l.PathOK && l.TSAOK)) text += ' ' + t('line.leaf.ko');
        const adv = `${esc(t('leaf.tree'))} ${esc(l.Tree)} · ${esc(t('leaf.index'))} ${l.Index} · ${esc(t('leaf.tsa'))} ${esc(l.TSATime || '—')} · ${esc(t('leaf.serial'))} ${esc(l.TSASerial || '—')}`;
        const tree = (l.Nodes || []).length > 1 ? `<details class="tree-details"><summary>${esc(t('tree.show'))}</summary><div class="tree-view" data-leaf="${k}"></div></details>` : '';
        items.push(checkItem(ok, title, text, adv, tree));
    });
    $('line-checks').innerHTML = items.join('');
    $('line-checks').querySelectorAll('.tree-view').forEach((el) => { el.innerHTML = drawTree(r.leaves[Number(el.dataset.leaf)]); });
    $('save-eml').disabled = !(m.Provided && m.Composed && m.OK);
    renderDossier();
    renderPreview();
    const keys = Object.keys(row).filter((k) => row[k] !== '').sort();
    $('line-row').innerHTML = '<tbody>' + keys.map((k) => `<tr><td>${esc(k)}</td><td class="mono">${esc(row[k])}</td></tr>`).join('') + '</tbody>';
    $('line-trace').textContent = (r.trace || []).join('\n');
    $('line-command').textContent = r.command || '';
}
// drawTree draws the way from the leaf of a fact to the root of its tree:
// at each level the node on the way and its neighbour, the neighbour's
// subtree folded with its leaf count; the root, which the token
// timestamps, at the top. Root and leaf hashes are the ones of the dossier.
function drawTree(l) {
    const nodes = l.Nodes || [], path = l.Path || [], n = l.LeafCount || 0, idx = l.Index || 0;
    const L = path.length;
    if (!L || nodes.length !== L + 1) return '';
    const W = 560, BW = 196, BH = 34, LH = 66, GAP = 36, cx = W / 2;
    const yOf = (k) => 10 + (L - k) * LH;
    const xs = [];
    for (let k = 0; k < L; k++) {
        const nodeLeft = path[k].position === 'RIGHT'; // the sibling is on the right: this node is the left child
        xs[k] = { node: nodeLeft ? cx - BW / 2 - GAP / 2 : cx + BW / 2 + GAP / 2, sib: nodeLeft ? cx + BW / 2 + GAP / 2 : cx - BW / 2 - GAP / 2 };
    }
    xs[L] = { node: cx };
    const box = (x, y, cls, l1, l2) => `<g class="${cls}"><rect x="${x - BW / 2}" y="${y}" width="${BW}" height="${BH}" rx="5"/><text x="${x}" y="${y + 14}">${esc(l1)}</text><text class="t2" x="${x}" y="${y + 27}">${esc(l2)}</text></g>`;
    let out = '';
    for (let k = L - 1; k >= 0; k--) {
        const y = yOf(k), yParent = yOf(k + 1) + BH, xParent = xs[k + 1].node;
        const span = 2 ** k, sibIdx = Math.floor(idx / span) ^ 1;
        const count = Math.max(0, Math.min((sibIdx + 1) * span, n) - sibIdx * span);
        const dup = count === 0;
        out += `<path class="tl main" d="M${xs[k].node},${y} L${xParent},${yParent}"/>`;
        out += `<path class="tl${dup ? ' dashed' : ''}" d="M${xs[k].sib},${y} L${xParent},${yParent}"/>`;
        let s1, cls = 'tn-sib';
        if (dup) { s1 = t('tree.dup'); cls += ' dup'; }
        else if (k === 0 && sibIdx === 0) { s1 = t('tree.linkLeaf'); cls += ' link'; }
        else if (k === 0) s1 = t('tree.leafOther', { i: sibIdx });
        else s1 = t('tree.subtree', { n: fmtNum(count) });
        out += box(xs[k].sib, y, cls, s1, short(path[k].hash, 24));
        out += box(xs[k].node, y, 'tn-path', k === 0 ? t('tree.leafYou', { i: idx }) : t('tree.node', { level: k }), short(nodes[k], 24));
    }
    out += box(cx, yOf(L), 'tn-root', t('tree.root'), short(nodes[L], 24));
    const legend = t('tree.legend', { i: fmtNum(idx), n: fmtNum(n), levels: fmtNum(L) });
    const H = yOf(0) + BH + 10;
    return `<svg viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" role="img" aria-label="${esc(legend)}">${out}</svg><p class="hint">${esc(legend)}</p>`;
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
    const first = d.sms
        ? `<dt>${esc(t('line.sms.title'))}</dt><dd><code>${esc(d.sms.expected || '—')}</code>${d.sms.composed ? ` · ${esc(t('line.sms.segments', { n: d.sms.segments }))} <span class="${d.sms.ok ? 'ok' : 'ko'}">${d.sms.ok ? '✓' : '✗'}</span>` : ''}</dd>`
        : `<dt>${esc(t('line.message.title'))}</dt><dd><code>${esc(m.hash || '—')}</code>${m.rebuilt ? ` · ${esc(m.source)} · ${esc(fmtBytes(m.size))} <span class="${m.ok ? 'ok' : 'ko'}">${m.ok ? '✓' : '✗'}</span>` : ''}</dd>`;
    $('line-dossier').innerHTML = `<dl class="facts">
        ${first}
        ${(d.renewalMessages || []).map((x) => `<dt>${esc(t('line.renewal_message.title'))}</dt><dd>${esc(x.msId)} · <code>${esc(x.hash || '—')}</code>${x.rebuilt ? ` · ${esc(x.source)} · ${esc(fmtBytes(x.size))} <span class="${x.ok ? 'ok' : 'ko'}">${x.ok ? '✓' : '✗'}</span>` : ''}</dd>`).join('')}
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
                ${l.journal ? `<dt>${esc(t('adv.journal'))}</dt><dd>${esc(t('adv.journal.text', { seq: l.journal.seq, kind: l.journal.kind, at: l.journal.at, hash: l.journal.hash, key: l.journal.keySha256 }))} ${ok(l.journal.ok)}${l.journal.note ? ` · <span class="ko">${esc(l.journal.note)}</span>` : ''}</dd>` : ''}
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
        <div class="tile ok"><div class="tile-n">${fmtNum(st.delivered)}</div><div class="tile-l">${esc(t(isSMS() ? 'stats.deliveredSMS' : 'stats.delivered'))}${esc(pct(st.delivered))}</div></div>
        <div class="tile ${st.notDelivered ? 'ko' : ''}"><div class="tile-n">${fmtNum(st.notDelivered)}</div><div class="tile-l">${esc(t('stats.notDelivered'))}${esc(pct(st.notDelivered))}</div></div>`;
    // A campaign of confidential codes: who read their link, as verified.
    const codes = state.outcome && state.outcome.report && state.outcome.report.Codes;
    if (codes && codes.Recipients) {
        const of = (n) => ' · ' + (100 * n / codes.Recipients).toFixed(1).replace('.', currentLang === 'fr' ? ',' : '.') + ' %';
        const unread = codes.Recipients - codes.RecipientsRead;
        $('stats-tiles').innerHTML += `
        <div class="tile-break"></div>
        <div class="tile ok"><div class="tile-n">${fmtNum(codes.RecipientsRead)}</div><div class="tile-l">${esc(t('stats.read'))}${esc(of(codes.RecipientsRead))}</div></div>
        <div class="tile"><div class="tile-n">${fmtNum(unread)}</div><div class="tile-l">${esc(t('stats.unread'))}${esc(of(unread))}</div></div>
        <div class="tile"><div class="tile-n">${fmtNum(codes.Refused)}</div><div class="tile-l">${esc(t('stats.refused'))}</div></div>
        <div class="tile"><div class="tile-n">${fmtNum(codes.RecipientsRenewed)}</div><div class="tile-l">${esc(t('stats.renewed'))}${codes.Revoked ? ' · ' + esc(t('stats.revoked', { n: fmtNum(codes.Revoked) })) : ''}</div></div>`;
    }
    $('stats-status').innerHTML = `<thead><tr><th>${esc(t('stats.byStatus'))}</th><th>${esc(t('stats.total'))}</th></tr></thead><tbody>` +
        (st.byStatus || []).map((x) => `<tr><td>${esc(x.status || '—')}</td><td>${fmtNum(x.count)}</td></tr>`).join('') + '</tbody>';
    const dom = (st.byDomain || []).slice(0, 12);
    $('stats-domain').hidden = !dom.length; // a campaign sent by SMS has no mail domain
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

// ------------------------------------------------------------------ print
//
// The verdict of the campaign and the card of a recipient print as shown:
// what the page displays is copied into #print-area, the only thing the
// print style keeps, under a header that names the deliverable, then the
// print dialog of the system opens. The procès-verbal PDF remains the
// document that counts; the printout says so.

const PRINT_KEEP = 120000; // ms: the dialog may still read the page once window.print() has returned
let printTimer = null;

function printClone(id) {
    const src = $(id);
    if (!src || src.hidden) return '';
    const c = src.cloneNode(true);
    c.removeAttribute('id');
    c.querySelectorAll('[id]').forEach((e) => e.removeAttribute('id'));
    return c.outerHTML;
}
function printHeader(title) {
    const i = state.info || {}, o = state.opened || {}, s = o.summary || {};
    const rows = [[t('print.deliverable'), esc(o.path || '')]];
    if (s.Campaign) rows.push([t('opened.campaign'), esc(s.Campaign)]);
    if (o.isZip) rows.push([t('print.archiveHash'), `<span class="mono">${esc(o.zipSha256)}</span>`]);
    rows.push([t('print.printed'), esc(t('print.printedAt', { date: fmtDate(new Date().toISOString()), version: i.version || '' }))]);
    return `<div class="print-brand">MailStone Notify Verify</div><h1>${esc(title)}</h1><table class="print-kv">${rows.map(([k, v]) => `<tr><td>${esc(k)}</td><td>${v}</td></tr>`).join('')}</table>`;
}
function printSheet(kind) {
    const area = $('print-area');
    let html = '';
    if (kind === 'line' && state.line) {
        const r = state.line, row = r.row || {};
        const tech = (r.leaves || []).map((l) => `<tr><td>${esc(t('adv.leaf.' + leafKind(l)))}</td><td class="mono">${esc(short(l.Hash, 24))}</td><td>${esc(l.Tree)} · ${l.Index}</td><td class="mono">${esc(short(l.Root, 24))}</td><td>${esc(l.TSATime || '—')}<br>${esc(l.TSASerial || '')}</td></tr>`).join('');
        html = printHeader(t('print.title.line')) + `<h2>${esc(r.msId)}${(row.recipient_email || row.recipient_phone) ? ' · ' + esc(row.recipient_email || row.recipient_phone) : ''}</h2>` + printClone('line-verdict') + printClone('line-checks') +
            `<h2>${esc(t('print.technical'))}</h2><table class="print-tech"><thead><tr><th>${esc(t('common.leaf'))}</th><th>${esc(t('leaf.hash'))}</th><th>${esc(t('leaf.tree'))} · ${esc(t('leaf.index'))}</th><th>${esc(t('leaf.root'))}</th><th>${esc(t('leaf.tsa'))}</th></tr></thead><tbody>${tech}</tbody></table>`;
    } else if (state.outcome || state.synth) {
        html = printHeader(state.outcome ? t('print.title.bundle') : t('print.title.synth')) + printClone('verdict') + printClone('checks') + printClone('problems') +
            (state.stats && !$('stats-block').hidden ? `<h2>${esc(t('stats.title'))}</h2>` + printClone('stats-tiles') + printClone('stats-status') : '');
    } else {
        toast(errorText('E_NO_RESULT'), { error: true });
        return;
    }
    clearTimeout(printTimer);
    area.innerHTML = `<div class="print-sheet">${html}<p class="print-note">${esc(t('print.note'))}</p></div>`;
    journalAdd('print', kind === 'line' ? t('print.title.line') + ' · ' + state.line.msId : t('print.title.bundle'), true);
    // Let the page settle before the dialog freezes the window.
    requestAnimationFrame(() => setTimeout(() => {
        window.print();
        printTimer = setTimeout(() => { area.replaceChildren(); }, PRINT_KEEP);
    }, 50));
}

// --------------------------------------------------------------- checksum
//
// A small calculator: the SHA-256 of any file, computed here, to compare
// with a fingerprint the application or a message shows, without leaving
// the window. The tape keeps the files hashed while the window is open.

const normHex = (v) => String(v || '').toLowerCase().replace(/[^0-9a-f]/g, '');

function openChecksum() {
    openModal(t('checksum.title'), `
        <p class="hint">${esc(t('checksum.hint'))}</p>
        <div class="form-row"><label for="ck-expected">${esc(t('checksum.expected'))}</label><input type="text" id="ck-expected" value="${esc(state.checksum.expected)}" placeholder="${esc(t('fp.placeholder'))}" spellcheck="false" autocomplete="off"></div>
        <div class="actions" style="margin-top:0"><button class="btn btn-primary" id="ck-choose">${esc(t('checksum.choose'))}</button><button class="btn btn-secondary" id="ck-clear">${esc(t('checksum.clear'))}</button></div>
        <div class="form-row" style="margin-top:14px"><label for="ck-text">${esc(t('checksum.text'))}</label><textarea id="ck-text" class="ck-text" rows="4" spellcheck="false" placeholder="${esc(t('checksum.textPlaceholder'))}"></textarea>
            <div class="ck-text-row"><label class="check"><input type="checkbox" id="ck-trim" checked> <span>${esc(t('checksum.trim'))}</span></label><button class="btn btn-secondary" id="ck-hash-text">${esc(t('checksum.hashText'))}</button></div>
            <p class="hint">${esc(t('checksum.textHint'))}</p></div>
        <ul class="tape" id="ck-tape"></ul>`);
    state.checksumOpen = true;
    $('ck-choose').onclick = async () => { try { const p = await Go().ChooseFile(t('checksum.dialog'), t('filter.any'), '*'); if (p) await hashInto(p); } catch (e) { fail(e, t('checksum.title')); } };
    $('ck-clear').onclick = () => { state.checksum.tape = []; renderTape(); };
    $('ck-hash-text').onclick = async () => {
        let text = $('ck-text').value;
        if ($('ck-trim').checked) text = text.replace(/[\r\n]+$/, '');
        if (!text) return;
        try {
            const d = await Go().HashText(text);
            const preview = text.split(/\r?\n/)[0];
            tapeAdd({ path: t('checksum.textEntry', { chars: fmtNum(text.length) }) + ' · ' + short(preview, 48), size: d.size, sha256: d.sha256 });
        } catch (e) { fail(e, t('checksum.title')); }
    };
    $('ck-expected').oninput = () => { state.checksum.expected = $('ck-expected').value; renderTape(); };
    renderTape();
}
async function hashInto(path) {
    const d = await Go().HashFile(path);
    tapeAdd({ path: d.path, size: d.size, sha256: d.sha256 });
}
// tapeAdd puts a computed fingerprint at the top of the tape and in the journal.
function tapeAdd(entry) {
    state.checksum.tape.unshift(entry);
    if (state.checksum.tape.length > 50) state.checksum.tape.length = 50;
    const exp = normHex(state.checksum.expected);
    const compared = exp.length === 64;
    journalAdd('hash', `${entry.path} · ${short(entry.sha256, 16)}${compared ? ' · ' + (exp === entry.sha256 ? t('checksum.same') : t('checksum.diff')) : ''}`, !compared || exp === entry.sha256);
    renderTape();
}
function renderTape() {
    const el = $('ck-tape');
    if (!el) return;
    const exp = normHex(state.checksum.expected);
    const tape = state.checksum.tape;
    el.innerHTML = tape.length ? tape.map((e, i) => `<li><div class="tape-name">${esc(e.path)} <span class="muted">· ${esc(fmtBytes(e.size))}</span></div><div class="sha">${esc(e.sha256)}</div><div class="tape-row"><span>${exp.length === 64 ? (exp === e.sha256 ? `<span class="same">✓ ${esc(t('checksum.same'))}</span>` : `<span class="diff">✗ ${esc(t('checksum.diff'))}</span>`) : ''}</span><button class="btn btn-secondary" data-copy-sha="${i}">${esc(t('checksum.copy'))}</button></div></li>`).join('')
        : `<li class="muted">${esc(t('checksum.empty'))}</li>`;
    el.querySelectorAll('[data-copy-sha]').forEach((b) => { b.onclick = () => copyText(tape[Number(b.dataset.copySha)].sha256); });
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
        else if (it.stage === 'secret') label = t('timeline.secret', { seq: it.seq, n: fmtNum(it.messages) });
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
    $('checksum-btn').onclick = openChecksum;
    $('modal-close').onclick = closeModal;
    $('modal').addEventListener('click', (e) => { if (e.target === $('modal')) closeModal(); });
    document.addEventListener('keydown', (e) => {
        if (e.key === 'Escape') closeModal();
        if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'p') {
            e.preventDefault();
            printSheet(state.view === 'lines' && !$('card-line').hidden ? 'line' : 'result');
        }
    });
    $('tokens-check').disabled = true;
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
    $('attest-pick').onclick = async () => { try { if (await Go().ChooseAttestations(t('dialog.attest'), t('filter.attest'))) await verifyFingerprints(); } catch (e) { fail(e); } };
    $('stellar-toggle').onchange = async () => { state.settings.stellar = $('stellar-toggle').checked; await saveSettings(); };
    $('save-pv').onclick = savePV;
    $('goto-lines').onclick = () => showView('lines');
    $('goto-timeline').onclick = () => showView('timeline');
    $('search-btn').onclick = doSearch;
    $('search-input').onkeydown = (e) => { if (e.key === 'Enter') doSearch(); };
    $('save-line-pdf').onclick = saveLinePDF;
    $('save-eml').onclick = saveEML;
    $('print-result').onclick = () => printSheet('result');
    $('print-line').onclick = () => printSheet('line');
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
        window.runtime.EventsOn('dropped', async (paths) => {
            if (!paths || !paths.length) return;
            // With the checksum window open, a dropped file is hashed, not opened.
            if (state.checksumOpen) {
                for (const p of paths) { try { await hashInto(p); } catch (e) { fail(e, t('checksum.title')); } }
                return;
            }
            // The fingerprints of the issuer (their CSV, or the file of attestations) dropped on an open proof archive are checked with it.
            if (/\.(json|csv)$/i.test(paths[0]) && state.opened && state.opened.kind === 'preuve') {
                try { if (await Go().UseAttestations(paths[0])) await verifyFingerprints(); } catch (e) { fail(e); }
                return;
            }
            openPath(paths[0]);
        });
        window.runtime.EventsOn('log', (m) => { logLines.push(m); const el = $('verify-log'); el.textContent = logLines.slice(-400).join('\n'); el.scrollTop = el.scrollHeight; if (document.body.classList.contains('advanced')) el.hidden = false; });
    }
    const dz = $('dropzone');
    const az = $('attest-drop');
    ['dragenter', 'dragover'].forEach((ev) => document.addEventListener(ev, (e) => { e.preventDefault(); dz.classList.add('over'); az.classList.add('over'); }));
    ['dragleave', 'drop'].forEach((ev) => document.addEventListener(ev, (e) => { e.preventDefault(); if (ev === 'drop' || !e.relatedTarget) { dz.classList.remove('over'); az.classList.remove('over'); } }));

    document.body.classList.remove('booting');
    if (state.info && state.info.startupPath) openPath(state.info.startupPath);
}

document.addEventListener('DOMContentLoaded', init);

// tokensText says why tokens fail: an authority the tool does not recognise is
// told apart from a token that is invalid or covers another root.
function tokensText(rep) {
    const untrusted = rep.TokensUntrusted || 0, other = rep.TokensKO - untrusted;
    const parts = [];
    if (untrusted) parts.push(t('check.tokens.untrusted', { ko: fmtNum(untrusted), n: fmtNum(rep.Tokens), signers: (rep.UntrustedSigners || []).join(', ') }));
    if (other) parts.push(t('check.tokens.ko', { ko: fmtNum(other), n: fmtNum(rep.Tokens) }));
    return parts.join(' ');
}
