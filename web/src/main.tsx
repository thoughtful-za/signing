import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router-dom";
import App from "./App";
import "./styles.css";
import "./styles/toolkit.css";
import "./styles/m3-layouts.css";
import "./styles/backdrop.css";
import "./styles/scrollbars.css";
import { ensureDeviceId } from "./deviceId";

ensureDeviceId();

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <BrowserRouter>
      <App />
    </BrowserRouter>
  </StrictMode>,
);
