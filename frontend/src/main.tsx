import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import { initialTheme } from "./components/ThemeToggle";
import { ToastProvider } from "./components/Toasts";
import "./styles.css";

// Apply the theme before the first paint, so dark mode never flashes white.
document.documentElement.dataset.theme = initialTheme();

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <ToastProvider>
      <App />
    </ToastProvider>
  </StrictMode>,
);
