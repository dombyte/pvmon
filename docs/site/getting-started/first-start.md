# First start

1. Start pvmon.
2. Find the setup code in the log. It is the value of the field `setup_code`.
3. Open the web interface.
4. Enter the setup code.
5. Create the first admin account.

A password must have a minimum of 12 characters. pvmon does not accept common passwords.

The setup code has 8 characters. You can use it one time. If pvmon starts again before you
use it, find the new code in the log.

## Add the devices

If the configuration has no meters, the overview has a link to add the first device. Later,
select **Settings**, **Devices and meters**, **Add device**.

1. **Device:** search for the profile of the device and select it.
2. **Connection:** select the connection type that the profile supports. Enter the address.
3. Select **Test** to read the device one time.
4. If a Modbus device does not answer, select **Try unit IDs**.
5. **Meters:** switch on the meters that you use. Set the category and the parent of each
   consumer.
6. **Check:** compare the values with the displays of your devices.
7. Select **Save configuration**.

The configuration needs exactly one grid meter. If a different device measures the grid,
select **Add another device** before you save.

pvmon cannot change the direction of a meter. It does not examine
[grid netting](/concepts/netting).

## Admin account from the command line

1. Stop pvmon.
2. Add the account:

   ```bash
   printf '%s\n' "$PASSWORD" | pvmon user add admin
   ```

## State of the system

- The page **Devices** shows the state of each device.
- `GET /health` gives the status 200 if pvmon operates. It gives 503 if a necessary part
  failed.
