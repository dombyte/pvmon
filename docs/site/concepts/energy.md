# Energy and data quality

## Calculation

pvmon calculates energy from the counters of the devices. It books the difference between
two polls. Live power is only for the display.

pvmon stores the data in intervals of 15 minutes. It calculates days, months, years and
total values from these intervals.

| Counter kind | Value from the device | Booked energy |
| --- | --- | --- |
| `lifetime` | a counter that only increases | the difference |
| `daily_reset` | a counter that the device resets each day | the difference, and the new value after a reset |
| `none` | power only | power × time between two good polls |

## A wrong server clock

A board without a battery clock can start with a wrong time. Until the clock is
synchronised, pvmon stores the readings and books them later with their true times. This
takes at most 2 hours. A reboot in this time loses the energy of devices without counters.

## Incorrect counter values

- After an outage, pvmon books the next counter step only when the reading after it
  confirms it.
- If a counter increases faster than `max_power` permits, pvmon waits. It reads the value
  again at the next poll. If the new value stays, pvmon starts from it. It books the step
  if the device can produce it since the value last changed (at most 5 minutes, plus the
  `interval` of a slowly fetched HTTP endpoint). If not, pvmon books no energy and marks
  the slots as incomplete.
- A power value of more than 10 × `max_power` is a bad reading. Pvmon ignores it.
- If you change the register, the scale or the device of a meter, pvmon starts from the new
  value. It books no difference to the old value. The same applies when you rename a device.
- If a `lifetime` counter stays clearly lower for 15 minutes, pvmon assumes a new meter.
  It starts from the new value. It books only the energy that the new meter counted since
  its first reading.

## Missing and estimated data

- pvmon does not show missing data as 0. A chart shows a gap.
- An incomplete period shows the number of complete days, as `n/m days`.
- The mark ≈ shows an estimate.
- pvmon bridges failed readings and restarts of up to 5 minutes. For a device with an
  interval of more than 150 seconds, the limit is two intervals.
- After a longer time without a reading, a counter shows how much energy flowed, but not
  when. The same applies to a counter without a power value. pvmon does not distribute this
  energy over that time. The day view shows a gap there.
- The day, month, year and lifetime values include this energy.
- If the outage includes midnight, the days are incomplete and do not include it. The month,
  year or lifetime that contains the complete outage includes it.
- For a device without a counter, the data of an outage stays missing.

## Time

pvmon uses the clock of the server for all timestamps. It does not use the clocks of the
devices. Keep the server clock correct.

A day has 96 intervals. On the days of a daylight saving time change, it has 92 or 100.

## Data quality button

The button at the top right of each page shows the share of expected 15-minute values for the
days on screen. Without a period, it shows today. Measured and estimated values count. Select
the button to see the incomplete series, the devices and the time of the newest poll.
