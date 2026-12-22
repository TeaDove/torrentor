import { appURL } from "./paths.js";

const form = document.getElementById("login-form");
const feedback = document.getElementById("login-status");
const submit = form.querySelector('button[type="submit"]');

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  feedback.hidden = true;
  submit.disabled = true;
  submit.textContent = "Signing in…";

  const fields = new FormData(form);

  try {
    const response = await fetch(appURL("api/login"), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ nickname: fields.get("nickname"), password: fields.get("password") }),
    });

    if (response.status === 401) throw new Error("The shared password is incorrect.");
    if (response.status === 400) {
      const problem = await response.json();
      throw new Error(problem.error);
    }
    if (!response.ok) throw new Error("Unable to sign in. Try again.");

    const next = new URLSearchParams(location.search).get("next") ?? "";
    const route = /^(?:history\/?|torrents\/[a-f0-9]{40}(?:\/watch\/[A-Za-z0-9_-]+={0,2})?\/?)$/i.test(next) ? next : "";
    if (/^rooms\/[a-z0-9]+$/i.test(next)) {
      location.replace(appURL(next) + location.hash);
      return;
    }
    location.replace(appURL(route));
  } catch (error) {
    feedback.textContent = error.message || "Unable to sign in. Try again.";
    feedback.classList.add("error");
    feedback.hidden = false;
  } finally {
    submit.disabled = false;
    submit.textContent = "Sign in";
  }
});
