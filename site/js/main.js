// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only
//
// Sito di ScribIdea, ripreso da quello di SQLNav: menu su schermi stretti,
// ombra della testata, copia dei comandi, comparsa allo scorrimento.
// Senza JavaScript la pagina resta completa e leggibile.
(() => {
    'use strict';

    // Testata: ombra quando la pagina è scorsa.
    const header = document.querySelector('.site-header');
    const onScroll = () => header && header.classList.toggle('scrolled', window.scrollY > 8);
    window.addEventListener('scroll', onScroll, { passive: true });
    onScroll();

    // Menu su schermi stretti.
    const toggle = document.querySelector('.menu-toggle');
    const links = document.getElementById('nav-links');
    if (toggle && links) {
        const setOpen = (open) => {
            links.classList.toggle('open', open);
            toggle.setAttribute('aria-expanded', String(open));
        };
        toggle.addEventListener('click', () => setOpen(!links.classList.contains('open')));
        links.addEventListener('click', (e) => { if (e.target.closest('a')) setOpen(false); });
        document.addEventListener('keydown', (e) => { if (e.key === 'Escape') setOpen(false); });
    }

    // Copia dei comandi negli appunti.
    document.querySelectorAll('.cmd').forEach((block) => {
        const btn = block.querySelector('.copy-btn');
        const pre = block.querySelector('pre');
        if (!btn || !pre || !navigator.clipboard) {
            if (btn) btn.hidden = true;
            return;
        }
        const label = btn.getAttribute('aria-label');
        btn.addEventListener('click', async () => {
            try {
                await navigator.clipboard.writeText(pre.textContent.trim());
                btn.classList.add('done');
                btn.setAttribute('aria-label', btn.dataset.done || label);
                setTimeout(() => {
                    btn.classList.remove('done');
                    btn.setAttribute('aria-label', label);
                }, 1800);
            } catch (_) { /* appunti non disponibili: il testo resta selezionabile */ }
        });
    });

    // Comparsa delle sezioni allo scorrimento.
    const reveal = document.querySelectorAll('.reveal');
    if ('IntersectionObserver' in window) {
        const io = new IntersectionObserver((entries) => {
            entries.forEach((entry) => {
                if (entry.isIntersecting) {
                    entry.target.classList.add('visible');
                    io.unobserve(entry.target);
                }
            });
        }, { rootMargin: '0px 0px -8% 0px' });
        reveal.forEach((el) => io.observe(el));
    } else {
        reveal.forEach((el) => el.classList.add('visible'));
    }
})();
