import { request, report } from "./request.js";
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
    await request(appURL("api/login"), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ nickname: fields.get("nickname"), password: fields.get("password") }),
    }, true);

    const next = fields.get("next") || "";
    location.replace(appURL(next) + (next.startsWith("rooms/") ? location.hash : ""));
  } catch (error) {
    report(error.status === 401 ? "The shared password is incorrect." : "Unable to sign in.", error);
  } finally {
    submit.disabled = false;
    submit.textContent = "Sign in";
  }
});
