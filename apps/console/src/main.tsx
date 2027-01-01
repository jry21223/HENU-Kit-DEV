import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App as AntApp, ConfigProvider } from "antd";
import zhCN from "antd/locale/zh_CN";
import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router-dom";
import App from "./App";
import { consoleBasePath } from "./lib/base-path";
import "./styles.css";
import { getConsoleTheme } from "./theme";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: false,
      refetchOnWindowFocus: false,
    },
  },
});

function usePrefersDarkScheme(): boolean {
  const [prefersDark, setPrefersDark] = useState(() => {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
      return false;
    }
    return window.matchMedia("(prefers-color-scheme: dark)").matches;
  });

  useEffect(() => {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
      return;
    }
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const update = (event: MediaQueryListEvent) => setPrefersDark(event.matches);
    setPrefersDark(media.matches);
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);

  return prefersDark;
}

function ConsoleRoot() {
  const prefersDark = usePrefersDarkScheme();
  return (
    <ConfigProvider locale={zhCN} theme={getConsoleTheme(prefersDark)}>
      <AntApp>
        <QueryClientProvider client={queryClient}>
          <BrowserRouter basename={consoleBasePath() || "/"}>
            <App />
          </BrowserRouter>
        </QueryClientProvider>
      </AntApp>
    </ConfigProvider>
  );
}

const rootEl = document.getElementById("app");
if (!rootEl) {
  throw new Error("Missing #app root element");
}

createRoot(rootEl).render(
  <StrictMode>
    <ConsoleRoot />
  </StrictMode>,
);
