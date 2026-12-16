// The time comes from a clock that is passed in, so that it can be set in tests.

export function info() {
  return {
    name: "Clock",
    description: "Business code takes the time from a Clock and never from time.Now.",
  };
}

export function check({ functions }) {
  const found = [];
  for (const f of functions) {
    if (f.test || !f.pkg.includes("/domain/")) continue;
    for (const u of f.uses)
      if (u.pkg === "time" && u.name === "Now")
        found.push({ path: f.path, line: u.line, text: `${f.name} takes the time from time.Now instead of the clock` });
  }
  return found;
}
