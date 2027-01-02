# Site model

pvmon reads **devices**. It calculates and shows values for **meters**.

| Term | Description | Example |
| --- | --- | --- |
| Site | The household. Each installation has one site | Home |
| Connection | A physical access path with an address | `tcp://10.0.0.5:502` |
| Device | A connection, a unit ID (Modbus) and a profile | Solis S6 |
| Profile | The description of a device model | `solis/s6-hybrid` |
| Meter | A measurement point with one role. One device supplies it | Roof, Grid, Wallbox |
| Channel | A value of a meter with a unit and a sign rule | `power`, `energy_in` |
| Series | The stored history of a channel or a site quantity | `grid/energy_in` |

## Series keys

The key of a meter series is `<meter ID>/<channel>`. The first part is the meter ID from
`meters`. It is not the device ID. One device can supply several meters:

```yaml
devices:
  wr1:  { address: "tcp://10.0.0.20:502", profile: solis/s6-hybrid }
  shed: { address: "http://10.0.0.40", profile: opendtu/total }

meters:
  pv:      { device: wr1, source: pv, label: Roof }
  battery: { device: wr1, source: battery }
  grid:    { device: wr1, source: grid }
  balcony: { device: shed, source: pv }
```

Here `wr1/energy_out` does not exist. `pv/energy_out` is the generation of the meter `pv`
only. `site/pv` is the sum of `pv` and `balcony`. pvmon reads and stores only the blocks
that have a meter.

## Roles and signs

| Role | A `power` above 0 is | Energy channels | More than one |
| --- | --- | --- | --- |
| `pv` | generation | `energy_out` | yes |
| `grid` | import | `energy_in` (import), `energy_out` (export) | no, exactly one is necessary |
| `battery` | discharge | `energy_in` (charge), `energy_out` (discharge), `soc` | yes |
| `consumer` | consumption | `energy_in` | yes, each with a category |
| `backup` | consumption on the backup output | `energy_in` | yes |
| `inverter` | AC output of an inverter, for diagnosis | `energy_out`, `energy_in` | yes |

The profile sets the signs. The web interface does not change them.

The consumer categories are `wallbox`, `heatpump`, `heater` and `other`.

## Parent meters

Each consumer has a parent: the site or a different meter. pvmon subtracts the consumer
from the consumption of its parent. Thus pvmon counts the energy one time.

For the PV strings (MPPT) of an inverter, set the total `pv` meter as their parent. pvmon
does not add the strings to the PV total. When the energy of a string is a share of that
total, as with Solis, the parent is required. If you set up such a string in the web
interface without a parent, pvmon sets the parent and gives a warning.

Such a string also needs the total meter itself. Without it, `config.yaml` is not valid, and
the web interface does not save the change. If an older version stored such a string, pvmon
starts and gives a warning.

## Changed meters

Your past totals stay when you remove, rename or change a meter. A new role, category or
parent counts from the change on. A removed meter counts only in the totals. pvmon does not
list it. To change the past too, use [`data reclass`](/reference/cli#correct-data).

The overview, the day view and the history show only the quantities of the configured
meters. For example, if you remove your only battery, these pages no longer show battery
energy. Reports and the API still show it for the past.

A meter that you remove and add again starts new. pvmon does not count the energy from the
time between. The day of a change can show as incomplete. Import old data before you remove or
rename meters. If you do not, `import-solis` can refuse the import.

## Site quantities

pvmon calculates the site quantities from the meters.

| Quantity | Definition |
| --- | --- |
| `site/pv` | Sum of the PV meters that have no parent, also removed ones |
| `site/grid_in`, `site/grid_out` | Import and export of the grid meter, after netting |
| `site/battery_in`, `site/battery_out` | Sum of the batteries |
| `site/soc` | State of charge of all batteries |
| `site/consumption` | PV + import − export + discharge − charge |
| `site/loadpoints/<category>` | Sum of the consumers of one category with the site as parent |
| `site/house_rest` | Consumption minus the consumers with the site as parent |
| `site/self_sufficiency` | (consumption − import) / consumption |
| `site/self_consumption` | (PV − export) / PV |

If each battery has a `capacity`, `site/soc` uses the capacities as weights. If not,
`site/soc` is the mean value, with the mark ≈.

A negative `site/house_rest` shows that the meter values do not agree.

## Grid meter and inverter

An inverter can report grid values also if you have a separate grid meter. In this case,
give the grid block of the inverter the role `inverter`.
