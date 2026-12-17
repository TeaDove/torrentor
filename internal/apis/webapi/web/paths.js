const basePath = new URL(document.baseURI).pathname;

export function appURL(path = "") {
  return basePath + path.replace(/^\//, "");
}

export function currentRoute() {
  return location.pathname.slice(basePath.length);
}

export function goToLogin() {
  const relativePath = currentRoute();
  const search = relativePath ? "?" + new URLSearchParams({ next: relativePath }) : "";
  location.assign(appURL("login") + search);
}
