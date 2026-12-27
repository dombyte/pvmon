import { inject, provide, ref, type InjectionKey, type Ref } from 'vue'
import { errorKey, probeDevice } from '@/api/client'
import type { ConfigObject, ProbeResult, ProfileInfo } from '@/api/types'
import {
  changesOf,
  detach,
  diagnostic,
  draftOf,
  proposeMeters,
  regrid,
  removeDevice,
  roleOf,
  upsert,
  type BlockInfo,
  type DraftObject,
} from './draft'

/** The state the wizard steps share (spec 11.14). */
export interface Wizard {
  orig: Ref<ConfigObject[]>
  /** The revision of orig; saving on an outdated one is refused. */
  rev: Ref<number>
  draft: Ref<DraftObject[]>
  profiles: Ref<ProfileInfo[]>
  /** The poll interval of devices without their own, for the "default" choice. */
  siteInterval: Ref<string>
  /** The newest probe per device; an error key when the request itself failed. */
  probes: Ref<Record<string, ProbeResult | { failed: string }>>
  blocksOf: (device: string) => BlockInfo[]
  /** A meter's role, from the profile when the meter names none. */
  roleOf: (meter: DraftObject) => string
  apply: (objs: DraftObject[], probe?: ProbeResult) => void
  /** Adds a meter for each of the device's blocks. */
  propose: (device: string, blocks: BlockInfo[]) => void
  /** Whether a block can get a meter; a second grid block may have no role left. */
  proposable: (device: string, block: BlockInfo) => boolean
  remove: (device: string) => void
  setMeter: (m: DraftObject) => void
  dropMeter: (id: string) => void
  probe: (device: string) => Promise<void>
  reset: (objects: ConfigObject[], rev?: number) => void
}

const key: InjectionKey<Wizard> = Symbol('wizard')

/** The probe of a device when it answered the request (it may still report an error). */
export function probeOf(w: Wizard, device: string): ProbeResult | undefined {
  const p = w.probes.value[device]
  return p && 'blocks' in p ? p : undefined
}

export function createWizard(): Wizard {
  const orig = ref<ConfigObject[]>([])
  const rev = ref(0)
  const draft = ref<DraftObject[]>([])
  const profiles = ref<ProfileInfo[]>([])
  const siteInterval = ref('')
  const probes = ref<Record<string, ProbeResult | { failed: string }>>({})

  function blocksOf(device: string): BlockInfo[] {
    const dev = draft.value.find((o) => o.kind === 'device' && o.id === device)
    const p = profiles.value.find((x) => x.id === dev?.body.profile)
    if (p) return p.blocks
    const probed = probes.value[device]
    if (probed && 'blocks' in probed) {
      return probed.blocks.map((b) => ({
        ...b,
        channels: b.channels.map((c) => c.name),
      }))
    }
    return []
  }

  /** Puts back the stored meters of the blocks, with their ID, label and history. */
  function restore(device: string, blocks: BlockInfo[]): void {
    const names = new Set(blocks.map((b) => b.name))
    const stored = draftOf(orig.value).filter(
      (o) =>
        o.kind === 'meter' &&
        o.body.device === device &&
        names.has(String(o.body.source)) &&
        !draft.value.some((x) => x.kind === 'meter' && x.id === o.id),
    )
    draft.value = upsert(draft.value, stored)
    relink(stored)
  }

  /** Undoes what dropping the restored meters did to the others. */
  function relink(restored: DraftObject[]): void {
    const ids = new Set(restored.map((m) => m.id))
    const meters = draft.value.filter((o) => o.kind === 'meter')
    const has = (id: unknown) => !id || id === 'site' || meters.some((m) => m.id === id)
    const gridBack = restored.some((m) => roleOf(m, blocksOf) === 'grid')
    draft.value = draft.value.map((o) => {
      if (o.kind !== 'meter' || o.locked) return o
      const before = orig.value.find((x) => x.kind === 'meter' && x.id === o.id)?.body
      const body = { ...o.body }
      const atTop = !body.parent || body.parent === 'site'
      if (ids.has(o.id) && !has(body.parent)) {
        // Its parent is still unticked.
        if (body.role === 'consumer') body.parent = 'site'
        else delete body.parent
      } else if (!ids.has(o.id) && atTop && ids.has(String(before?.parent))) {
        body.parent = before!.parent
      } else if (gridBack && !ids.has(o.id) && roleOf(o, blocksOf) === 'grid') {
        // It stood in for the grid meter that is back now.
        return { ...o, body: diagnostic(body) }
      }
      return { ...o, body }
    })
  }

  /** Adds the meters proposed for blocks (all, or only the suggested ones) and turns an
   * inverter's grid meter diagnostic when a dedicated one arrives. */
  function propose(device: string, blocks: BlockInfo[], all: boolean): void {
    const { proposals, demote } = proposeMeters(device, blocks, {
      draft: draft.value,
      probe: probeOf(w, device),
      blocksOf,
      saved: (id) => orig.value.some((o) => o.kind === 'meter' && o.id === id),
    })
    const gone = new Set(demote.map((d) => d.from))
    const kept = draft.value.filter((o) => !(o.kind === 'meter' && gone.has(o.id)))
    const meters = proposals.filter((p) => all || p.include).map((p) => p.meter)
    draft.value = upsert(kept, [...demote.map((d) => d.meter), ...meters])
  }

  const w: Wizard = {
    orig,
    rev,
    draft,
    profiles,
    siteInterval,
    probes,
    blocksOf,
    roleOf: (m) => roleOf(m, blocksOf),
    /** Adds or replaces a device; a new one gets the proposed meters at once. */
    apply(objs, probe) {
      const dev = objs.find((o) => o.kind === 'device')
      if (!dev) return
      const isNew = !draft.value.some((o) => o.kind === 'device' && o.id === dev.id)
      draft.value = upsert(draft.value, objs)
      if (probe) probes.value = { ...probes.value, [dev.id]: probe }
      if (isNew) propose(dev.id, blocksOf(dev.id), false)
    },
    propose(device, blocks) {
      restore(device, blocks)
      propose(device, blocks, true)
    },
    proposable: (device, block) =>
      proposeMeters(device, [block], { draft: draft.value, blocksOf }).proposals.length > 0 ||
      orig.value.some(
        (o) => o.kind === 'meter' && o.body.device === device && o.body.source === block.name,
      ),
    remove(device) {
      const grid = draft.value.some(
        (o) => o.kind === 'meter' && o.body.device === device && w.roleOf(o) === 'grid',
      )
      const kept = removeDevice(draft.value, device)
      draft.value = grid ? regrid(kept, blocksOf) : kept
    },
    setMeter(m) {
      const old = draft.value.find((o) => o.kind === 'meter' && o.id === m.id)
      const changed = old && roleOf(old, blocksOf) !== roleOf(m, blocksOf)
      draft.value = upsert(changed ? detach(draft.value, [m.id]) : draft.value, [m])
    },
    dropMeter(id) {
      const gone = draft.value.find((o) => o.kind === 'meter' && o.id === id)
      const kept = detach(
        draft.value.filter((o) => o !== gone),
        [id],
      )
      draft.value = gone && w.roleOf(gone) === 'grid' ? regrid(kept, blocksOf) : kept
    },
    /** Probes a device of the draft with its pending changes. */
    async probe(device) {
      const mine = changesOf(orig.value, draft.value).filter(
        // A removed connection is still used by a device that the probe does not include.
        (c) => c.kind !== 'meter' && (c.id === device || (c.kind === 'connection' && !!c.body)),
      )
      try {
        const res = await probeDevice(mine, device)
        probes.value = { ...probes.value, [device]: res }
      } catch (err) {
        probes.value = { ...probes.value, [device]: { failed: errorKey(err) } }
      }
    },
    reset(objects, at = rev.value) {
      rev.value = at
      orig.value = objects
      draft.value = draftOf(objects)
      probes.value = {}
    },
  }
  provide(key, w)
  return w
}

export function useWizard(): Wizard {
  const w = inject(key)
  if (!w) throw new Error('useWizard outside the wizard')
  return w
}
