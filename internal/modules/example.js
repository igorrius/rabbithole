// Kafka consumers of sarama. Every module exports these three functions.

export function info() {
  return {
    name: "Kafka consumers (Sarama)",
    tag: "kafka", // shown next to the routes
    description: "What handles messages of a consumer group, and functions that read a partition.",
    libraries: ["github.com/IBM/sarama"],
  };
}

// What to look for in the code. detect() gets one fact for every place.
export function interests() {
  const pkg = "github.com/IBM/sarama";
  return {
    calls: [
      { pkg, recv: "ConsumerGroup", name: "Consume" },
      { pkg, recv: "Consumer", name: "ConsumePartition" },
    ],
  };
}

const text = (v) => (v.items?.length ? v.items.map(text).join(", ") : (v.const ?? v.text));

export function detect({ facts }) {
  const found = [];
  for (const f of facts) {
    const { func, args } = f.call;
    if (func.name === "Consume" && args.length === 3)
      // The method ConsumeClaim of the third argument handles the messages.
      found.push({ fact: f.id, label: "consume " + text(args[1]), run: { value: args[2].id, method: "ConsumeClaim" } });
    else if (func.name === "ConsumePartition" && args.length === 3)
      // Messages are read in a loop around the call.
      found.push({ fact: f.id, label: "consume " + text(args[0]), run: { around: true } });
  }
  return found;
}
