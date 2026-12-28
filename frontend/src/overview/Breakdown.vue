<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { formatPower, type Lang } from "@/format";
import type { SiteModel } from "@/api/types";
import Sheet from "@/components/Sheet.vue";
import { useLayout } from "@/layout/mode";
import { directed, meterLabel, type Lookup, type RolePower } from "./power";

const props = defineProps<{
  node: RolePower | null;
  label: string;
  site: SiteModel;
  get: Lookup;
}>();
const emit = defineEmits<{ close: [] }>();
const { t, locale } = useI18n();
const { phone } = useLayout();
const dialog = ref<InstanceType<typeof Sheet> | null>(null);

watch(
  () => props.node,
  (n) => {
    if (n) dialog.value?.show();
    else dialog.value?.close();
  },
);

const rows = computed(() =>
  (props.node?.meters ?? []).map((id) => ({
    id,
    label: meterLabel(props.site, id, {
      backup: t("roles.backup"),
      ofWhich: (name) => t("flow.ofWhich", { name }),
    }),
    power: props.get(`${id}/power`),
  })),
);
const fmt = (w: number | undefined) => formatPower(w, locale.value as Lang);
/** Battery and grid: magnitude plus "charging" / "import" etc. instead of a sign. */
const value = (w: number | undefined) => {
  const d = directed(props.node?.kind ?? "pv", w);
  const dir = d.dir === null ? "" : `${dirText.value[d.dir]} `;
  return { dir, power: fmt(d.power) };
};
const dirText = computed(() => ({
  charging: t("flow.charging"),
  discharging: t("flow.discharging"),
  import: t("flow.import"),
  export: t("flow.export"),
}));
</script>

<template>
  <Sheet
    ref="dialog"
    :label="label"
    :bottom="phone"
    :class="phone ? '' : 'm-auto w-[min(26rem,calc(100%-2rem))]'"
    @close="emit('close')"
  >
    <div v-if="node">
      <dl class="flex flex-col">
        <div
          class="flex justify-between border-b border-line py-2 font-semibold"
        >
          <dt>{{ t("flow.total") }}</dt>
          <dd class="tabular-nums">
            <span class="font-normal text-ink-2">{{ value(node.power).dir }}</span>
            {{ value(node.power).power }}
          </dd>
        </div>
        <div v-for="r in rows" :key="r.id" class="flex justify-between py-2">
          <dt class="truncate text-ink-2">{{ r.label }}</dt>
          <dd class="shrink-0 tabular-nums">
            <span class="text-ink-2">{{ value(r.power).dir }}</span>
            {{ value(r.power).power }}
          </dd>
        </div>
      </dl>
    </div>
  </Sheet>
</template>
