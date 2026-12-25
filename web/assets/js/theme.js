// Applies the saved theme before first paint (avoids a flash of the wrong theme).
(function () {
  try {
    var t = localStorage.getItem('dumpcat-theme');
    if (t === 'light' || t === 'dark') document.documentElement.setAttribute('data-theme', t);
  } catch (e) { /* storage unavailable */ }
})();

(function () {
  let lang = new URL(location.href).searchParams.get('lang');
  if (lang !== 'en' && lang !== 'ar') {
    try { lang = localStorage.getItem('dumpcat-language'); } catch { /* use Arabic */ }
  }
  if (lang === 'en') {
    document.documentElement.lang = 'en';
    document.documentElement.dir = 'ltr';
    document.addEventListener('DOMContentLoaded', () => {
      const loading = document.querySelector('#root > .loading-page');
      if (loading) loading.textContent = 'Loading…';
    });
  }
})();
