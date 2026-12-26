(function () {
  var saved = null;
  try {
    saved = localStorage.getItem("gdw.theme");
  } catch (e) {
    /* storage can be blocked; fall back to the system preference */
  }
  var dark = saved ? saved === "dark" : matchMedia("(prefers-color-scheme: dark)").matches;
  document.documentElement.classList.toggle("dark", dark);
})();
