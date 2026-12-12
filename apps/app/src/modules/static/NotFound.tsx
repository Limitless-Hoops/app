import { BrandLogo, Button, PageShell } from "@lh/ui";
import { useNavigate } from "react-router-dom";

export default function NotFound() {
  const navigate = useNavigate();

  return (
    <PageShell maxWidth="md" contentClassName="text-center">
      <BrandLogo
        size="md"
        onClick={() => navigate("/")}
        className="mb-8 opacity-75 hover:opacity-100 transition-opacity duration-200"
      />

      <h1 className="text-4xl font-display font-bold uppercase tracking-tight text-white sm:text-5xl mb-2 lh-enter-up">
        Airball!
      </h1>

      <h2
        className="text-sm sm:text-base font-semibold mb-3 uppercase tracking-widest text-zinc-300 lh-enter-up"
        style={{ animationDelay: "60ms" }}
      >
        404 - Out of Bounds
      </h2>

      <p
        className="mb-6 text-sm text-zinc-400 max-w-sm leading-relaxed lh-enter-up"
        style={{ animationDelay: "120ms" }}
      >
        Looks like you stepped out of bounds or the page you're looking for got traded. Let's get you back in the game.
      </p>

      <Button
        onClick={() => navigate("/")}
        className="w-full sm:w-auto sm:min-w-48 lh-enter-up"
        style={{ animationDelay: "180ms" }}
      >
        Return to court
      </Button>
    </PageShell>
  );
}
