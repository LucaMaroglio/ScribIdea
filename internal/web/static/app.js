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
        const label = button.textContent;
        let timer;
        button.hidden = false;
        button.addEventListener('click', async () => {
            let text = button.dataset.done;
            try {
                await copy(button.dataset.copy);
            } catch (_) {
                text = button.dataset.failed;
            }
            button.textContent = text;
            if (status) status.textContent = text;
            clearTimeout(timer);
            timer = setTimeout(() => {
                button.textContent = label;
                if (status) status.textContent = '';
            }, 2000);
        });
    });
})();
