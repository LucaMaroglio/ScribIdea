// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only
//
// Pulsanti «Copia». Restano nascosti se il browser non dà accesso agli appunti,
// per esempio senza HTTPS; tutto il resto funziona senza JavaScript.
(() => {
    'use strict';
    if (!navigator.clipboard) return;

    const status = document.getElementById('copy-status');

    const load = async (url) => {
        const res = await fetch(url, { redirect: 'error' }); // sessione scaduta: rimanda all'accesso
        if (!res.ok) throw new Error(res.status);
        return res.text();
    };

    const copy = async (url) => {
        // Safari accetta la scrittura solo se inizia subito dopo il clic.
        if (window.ClipboardItem && navigator.clipboard.write) {
            const text = load(url).then((t) => new Blob([t], { type: 'text/plain' }));
            await navigator.clipboard.write([new ClipboardItem({ 'text/plain': text })]);
        } else {
            await navigator.clipboard.writeText(await load(url));
        }
    };

    document.querySelectorAll('button[data-copy]').forEach((button) => {
        const tip = button.dataset.tip;
        const icon = button.querySelector('use');
        let timer;
        const show = (text, name, state) => {
            button.dataset.tip = text;
            icon.setAttribute('href', name);
            button.classList.remove('done', 'failed');
            if (state) button.classList.add(state);
            if (status) status.textContent = state ? text : '';
        };
        button.hidden = false;
        button.addEventListener('click', async () => {
            try {
                await copy(button.dataset.copy);
                show(button.dataset.done, '#i-check', 'done');
            } catch (_) {
                show(button.dataset.failed, '#i-close', 'failed');
            }
            clearTimeout(timer);
            timer = setTimeout(() => show(tip, '#i-copy', ''), 2000);
        });
    });
})();
