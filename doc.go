// Package roborocksdk connects to Roborock robot vacuums.
//
// Logging in requires Roborock's cloud, which issues the key each vacuum
// encrypts its traffic with. [Client] handles that part:
//
//	client := roborocksdk.NewClient()
//	challenge, err := client.RequestCode(ctx, "you@example.com")
//	// ... the user reads the code Roborock emailed them ...
//	account, err := client.Login(ctx, challenge, code)
//	home, err := client.Home(ctx, account)
//
// Both [Account] and [Home] can be stored as JSON and reused, and should be:
// Roborock limits how often they can be requested. They contain secrets.
//
// A [Device] then talks to a vacuum directly over the LAN:
//
//	device, err := roborocksdk.NewDevice(account, home.Devices[0], roborocksdk.WithRooms(home.Rooms))
//	defer device.Close()
//	status, err := device.Status(ctx)
//	err = device.CleanRooms(ctx, []int{16}, 1)
//	err = device.Dock(ctx)
//	m, err := device.Map(ctx)
//
// Commands return once the vacuum has accepted them. Not every vacuum has all
// features; it returns [ErrUnsupportedMethod] or a [DeviceError] for those it lacks.
//
// Vacuums only hand out their map through Roborock's MQTT broker, so
// [Device.Map] uses the cloud. So does finding a vacuum's address if it can't be
// discovered on the LAN; pass [WithAddress] to avoid that.
//
// Only vacuums using protocol version 1.0 are supported. That is most of them,
// but not the B01 models (such as the Q7 and Q10 series), washers or wet-dry vacuums.
package roborocksdk
