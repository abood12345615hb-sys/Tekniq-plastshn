// Runs before first paint so the panel never flashes the wrong theme.
(function () {
  var p = {};
  try { p = JSON.parse(localStorage.getItem('tekniq.look') || '{}'); } catch (e) { /* first visit */ }
  var dark = p.theme === 'dark' || (p.theme !== 'light' && !matchMedia('(prefers-color-scheme: light)').matches);
  var d = document.documentElement;
  d.dataset.theme = dark ? 'dark' : 'light';
  d.dataset.fx = p.fx === false ? 'off' : 'on';
})();
