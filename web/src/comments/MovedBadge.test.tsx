import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import { MovedBadge } from "./MovedBadge";

it("names the file a comment comes from", () => {
  const html = renderToStaticMarkup(<MovedBadge from="internal/shop/cart.go" />);
  expect(html).toContain("moved from cart.go");
  expect(html).toContain("Written in internal/shop/cart.go");
  expect(renderToStaticMarkup(<MovedBadge />)).toBe("");
});

it("names what the function was called", () => {
  const renamed = renderToStaticMarkup(<MovedBadge was="Cart.Total" />);
  expect(renamed).toContain(">renamed from Cart.Total<");
  expect(renamed).toContain("It was called Cart.Total when this was written.");
  const both = renderToStaticMarkup(<MovedBadge from="internal/shop/cart.go" was="Total" />);
  expect(both).toContain(">moved from cart.go, was Total<");
  expect(both).toContain("Written in internal/shop/cart.go. The function has been moved here since. It was called Total when this was written.");
});
