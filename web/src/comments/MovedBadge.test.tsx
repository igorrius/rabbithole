import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import { MovedBadge } from "./MovedBadge";

it("names the file a comment comes from", () => {
  const html = renderToStaticMarkup(<MovedBadge from="internal/shop/cart.go" />);
  expect(html).toContain("moved from cart.go");
  expect(html).toContain("Written in internal/shop/cart.go");
  expect(renderToStaticMarkup(<MovedBadge />)).toBe("");
});
