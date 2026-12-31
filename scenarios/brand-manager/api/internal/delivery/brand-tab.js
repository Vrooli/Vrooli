(() => {
  const icon = document.querySelector("link[data-dark-icon]");
  if (!icon) return;
  const light = icon.href;
  const theme = matchMedia("(prefers-color-scheme: dark)");
  const update = () => { icon.href = theme.matches ? icon.dataset.darkIcon : light; };
  update();
  theme.addEventListener("change", update);
})();
