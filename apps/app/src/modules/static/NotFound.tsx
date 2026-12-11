import { BrandLogo, Button, PageShell } from "@lh/ui";
import { useNavigate } from "react-router-dom";

export default function NotFound() {
  const navigate = useNavigate();

  return (
    <PageShell maxWidth="md" contentClassName="text-center">
      <BrandLogo
        size="md"
        onClick={() => navigate("/")}
        className="mb-12 opacity-60 hover:opacity-100 transition-opacity duration-500"
      />

      <h1 className="text-5xl font-extrabold uppercase tracking-tight text-white sm:text-7xl drop-shadow-md mb-2 animate-in fade-in slide-in-from-bottom-4 duration-700">
        Airball!
      </h1>

      <h2 className="text-xl font-bold mb-6 uppercase tracking-widest text-white/80 animate-in fade-in slide-in-from-bottom-6 duration-700 delay-100 fill-mode-both">
        404 - Out of Bounds
      </h2>

      <p className="mb-10 text-sm text-white/60 sm:text-base font-medium max-w-sm leading-relaxed animate-in fade-in slide-in-from-bottom-8 duration-700 delay-200 fill-mode-both">
        Looks like you stepped out of bounds or the page you're looking for got traded. Let's get you back in the game.
      </p>

      <Button
        size="lg"
        onClick={() => navigate("/")}
        className="w-full sm:w-3/4 animate-in fade-in zoom-in duration-700 delay-300 fill-mode-both"
      >
        Return to Court
      </Button>
    </PageShell>
  );
}
