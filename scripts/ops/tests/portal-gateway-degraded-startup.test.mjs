import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const repository = join(dirname(fileURLToPath(import.meta.url)), "../..", "..");
const compose = readFileSync(join(repository, "docker-compose.henukit.yml"), "utf8");

function serviceBlock(name) {
  const match = compose.match(new RegExp(`^  ${name}:\\n([\\s\\S]*?)(?=^  \\S)`, "m"));
  assert.ok(match, `missing ${name} service`);
  return match[0];
}

function dependsOnBlock(name) {
  const block = serviceBlock(name);
  const match = block.match(/\n    depends_on:\n([\s\S]*?)(?=\n    (?:expose|restart|profiles|healthcheck|mem_limit|volumes|environment|build|image|$))/);
  assert.ok(match, `${name} must declare depends_on explicitly`);
  return match[1];
}

test("student entry starts with only identity and coordination dependencies", () => {
  const dependencies = dependsOnBlock("portal-gateway");

  assert.match(dependencies, /redis:\n\s+condition: service_healthy/);
  assert.match(dependencies, /platform-core:\n\s+condition: service_started/);
  for (const optionalProduct of ["portal-api", "food", "account-portfolio", "library", "career-opportunities"]) {
    assert.doesNotMatch(dependencies, new RegExp(`^\\s+${optionalProduct}:`, "m"), `${optionalProduct} must not gate gateway startup`);
  }
  assert.equal((dependencies.match(/condition: service_healthy/gi) ?? []).length, 1, "only Redis health may gate gateway startup");
});

test("Portal still waits for the gateway process, not optional products", () => {
  const portalDependencies = dependsOnBlock("portal");
  assert.match(portalDependencies, /- portal-gateway/);
  assert.doesNotMatch(portalDependencies, /food|library|career-opportunities|account-portfolio|portal-api/);
});
