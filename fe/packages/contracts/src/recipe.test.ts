// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { readdirSync, readFileSync } from "node:fs"
import { join } from "node:path"
import Ajv2020 from "ajv/dist/2020"
import { describe, expect, it } from "vitest"

const root = join(import.meta.dirname, "../../../../schema/recipe")
const validate = new Ajv2020({ allErrors: true }).compile(
  JSON.parse(readFileSync(join(root, "v1.schema.json"), "utf8"))
)
const load = (kind: string) =>
  readdirSync(join(root, "examples", kind)).map(
    (f) =>
      [
        f,
        JSON.parse(readFileSync(join(root, "examples", kind, f), "utf8")),
      ] as const
  )

describe("recipe schema v1", () => {
  it.each(load("valid"))("accepts %s", (_, recipe) => {
    expect(validate(recipe), JSON.stringify(validate.errors)).toBe(true)
  })

  it.each(load("invalid"))("rejects %s", (_, recipe) => {
    expect(validate(recipe)).toBe(false)
    expect(validate.errors?.length).toBeGreaterThan(0)
  })

  it("points at the offending field", () => {
    validate(
      JSON.parse(
        readFileSync(join(root, "examples/invalid/negative-ms.json"), "utf8")
      )
    )
    expect(validate.errors?.map((e) => e.instancePath)).toEqual([
      "/segments/0/start_ms",
    ])
  })
})
