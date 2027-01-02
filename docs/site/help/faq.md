# Troubleshooting

## The setup code is lost

Start pvmon again. If no account exists, pvmon writes a new code to the log.

## A password is lost

1. Stop pvmon.
2. Set a new password:

   ```bash
   printf '%s\n' "$PASSWORD" | pvmon user reset-password admin
   ```

## The web interface cannot change a setting

`config.yaml` or an environment variable defines the setting. Change it there.

## pvmon does not start

1. Read the log. pvmon shows each configuration error with the path of the key, for example
   `meters.grid.device: unknown device "meterr"`.
2. Correct the errors.
3. Run `pvmon config validate`.

## A Modbus device reports "illegal data address"

Set `read: direct` for this device.

## A Modbus device is offline frequently

Many gateways and RS485 buses can answer only one request at a time.

- Give all devices of one bus the same connection.
- Increase the poll interval.
- Make sure that no other program reads the device.

## A device has the state `stale`

The device answers, but a PV counter did not move for 2 hours while the PV power was high
enough to move it. Restart the device or its data logger.

## Why is my inverter's PV total higher than in pvmon?

The total on the inverter counts from its installation. pvmon does not read this total. For
Solis, pvmon reads the PV counter of the current day (register 33035, steps of 0.1 kWh) and
adds the differences between readings. Examine these causes:

- **Start date.** pvmon counts from its first reading. It does not have the energy from
  before, except an [imported solis history](/guides/import-solis).
- **Outages.** If pvmon cannot read the inverter while its daily counter resets, the energy
  after the last reading of that day is lost. After more than 25 hours, the days between are
  lost too. A profile with a `lifetime` counter keeps this energy in month, year and lifetime
  values.
- **Days with an outage.** A day value does not include energy of an outage that goes past
  midnight. Thus the sum of the days can be lower than the month.
- **Rejected steps.** pvmon does not book a counter step that is not plausible. The slots
  then show as incomplete.
- **Changed settings.** After a change of the device ID, the register or the scale, the first
  reading books no energy. A meter that you removed and added again does not count the time
  between.
- **Meters.** `site/pv` contains only configured or earlier configured PV meters. A second
  inverter without a meter does not count. `pv/energy_out` is one meter only, refer to
  [Series keys](/concepts/site-model#series-keys).

An incomplete period shows `n/m days` in the history. For what you can repair, refer to
[Correct data](/reference/cli#correct-data).

## Import and export are higher than on the utility meter

Refer to [Grid netting](/concepts/netting).

## A day shows `n/m days` or the mark ≈

Refer to [Energy and data quality](/concepts/energy).

## The browser cannot install the app

The browser must use HTTPS or `localhost`.
