import { createRoot } from "react-dom/client";
import { App } from "./App";
import { Broken } from "./Broken";
import "./theme.css";

createRoot(document.getElementById("root")!).render(
  <Broken>
    <App />
  </Broken>,
);
