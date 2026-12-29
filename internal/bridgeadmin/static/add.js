// Suggest the alias from the display name until the alias is edited by hand.
// The server applies the same rule (SuggestAlias) when the alias is blank.
(function () {
  var name = document.getElementById("display_name");
  var alias = document.getElementById("alias");
  var preview = document.getElementById("alias-preview");
  var edited = alias.value !== "";
  var fold = { "ß": "ss", "æ": "ae", "œ": "oe", "ø": "o" };
  function suggest(s) {
    s = s.toLowerCase().normalize("NFD").replace(/[̀-ͯ]/g, "");
    s = s.replace(/[ßæœø]/g, function (c) { return fold[c]; });
    return s.replace(/['’]/g, "").replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 48).replace(/-+$/, "");
  }
  function show() { preview.textContent = alias.value || "alias"; }
  name.addEventListener("input", function () { if (!edited) { alias.value = suggest(name.value); show(); } });
  alias.addEventListener("input", function () { edited = alias.value !== ""; show(); });
})();
