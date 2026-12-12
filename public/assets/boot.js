// Runs before the first paint, from a plain script in <head>.
(function () {
  var root = document.documentElement;

  // Show the header links as the last page left them, so they don't pop in
  // on every page. shell.js corrects them once the server has answered.
  try {
    var nav = JSON.parse(sessionStorage.getItem('byteboard.nav'));
    if (nav) { root.dataset.auth = nav[0]; root.dataset.install = nav[1]; }
  } catch (e) { /* no storage: the links appear when the server answers */ }

  // Tell the page transition which way we're going, so going back to the
  // overview leaves the other way. (style.css: active-view-transition-type)
  var depth = function (url) {
    var p = new URL(url).pathname;
    return p === '/' || p === '/index.html' ? 0 : 1;
  };
  var goingBack = function (a) {
    if (!a || !a.from || !a.entry) return false;
    if (a.navigationType === 'traverse') return a.entry.index < a.from.index;
    return depth(a.entry.url) < depth(a.from.url);
  };
  addEventListener('pageswap', function (e) {
    if (e.viewTransition && goingBack(e.activation)) e.viewTransition.types.add('back');
  });
  addEventListener('pagereveal', function (e) {
    if (e.viewTransition && window.navigation && goingBack(navigation.activation)) e.viewTransition.types.add('back');
  });
})();
