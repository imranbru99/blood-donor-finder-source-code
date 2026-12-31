(() => {
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];
  // copy and share buttons also work in parts that were loaded later
  const copy = async (text, field) => {
    try { await navigator.clipboard.writeText(text); } catch { if (field) { field.focus(); field.select(); document.execCommand('copy'); } }
  };
  document.addEventListener('click', async e => {
    const b = e.target.closest('[data-copy],[data-sharetext],[data-copylink]');
    if (!b) return;
    const f = b.closest('.sharebox')?.querySelector('textarea'), text = b.dataset.copylink || f?.value || '';
    if ('sharetext' in b.dataset) { try { await navigator.share({ text }); } catch { /* closed by the person */ } return; }
    await copy(text, f);
    const old = b.textContent; b.textContent = b.dataset.done; setTimeout(() => { b.textContent = old; }, 1600);
  });
  // time until the next wave, counted with the clock of the server
  const start = Date.now();
  const paint = () => {
    $$('[data-until]').forEach(el => {
      const left = Math.round(el.dataset.until - el.dataset.now - (Date.now() - (el._at ||= el.isConnected ? Date.now() : start)) / 1000);
      if (left > 0 && left < 6000) {
        const bn = document.documentElement.lang === 'bn', t = Math.floor(left / 60) + ':' + String(left % 60).padStart(2, '0');
        el.textContent = (bn ? 'পরের ধাপ ' : 'Next wave ') + (bn ? t.replace(/\d/g, d => '০১২৩৪৫৬৭৮৯'[d]) : t);
      }
    });
    if (navigator.share) $$('[data-sharetext][hidden]').forEach(b => { b.hidden = false; });
  };
  paint(); setInterval(paint, 1000);
  // a district menu shortens the long list of upazilas
  $$('.place').forEach(p => {
    const d = p.querySelector('.jsdist'), u = p.querySelector('select[name]'), all = [...u.children];
    const show = keep => {
      const old = u.value;
      u.replaceChildren(...all.filter(o => o.tagName !== 'OPTGROUP' || d.value === '0' || o.dataset.d === d.value));
      u.value = keep ? old : '';
    };
    d.hidden = false;
    if (u.value) { d.value = String(Math.floor(u.value / 100)); show(true); }
    d.onchange = () => show(false);
  });
  $$('[data-other]').forEach(s => {
    const o = document.getElementById(s.dataset.other), set = () => { o.hidden = s.value !== '0'; };
    set(); s.addEventListener('change', set);
  });
})();
