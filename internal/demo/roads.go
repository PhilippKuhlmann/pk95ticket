package demo

import (
	"context"

	"pk95ticket/internal/store"
)

// seedRoads writes down ways as the map service would tell them: the demo asks nobody. The addresses
// are examples, so the ways lead through Berlin, to public places. Data from OpenStreetMap, ODbL.
func seedRoads(ctx context.Context, st *store.Store, start string, targets []string) error {
	drives := []store.Drive{
		{Meters: 7766, Seconds: 1333, Line: [][2]float64{{13.4137, 52.5229}, {13.414, 52.5231}, {13.4165, 52.5219}, {13.4167, 52.5221}, {13.4125, 52.524}, {13.4119, 52.524}, {13.41, 52.5227}, {13.4029, 52.5191}, {13.3996, 52.5178}, {13.3888, 52.5171}, {13.3877, 52.5239}, {13.3765, 52.5221}, {13.3748, 52.5231}, {13.3728, 52.5235}, {13.3704, 52.5233}, {13.368, 52.5223}, {13.3571, 52.5237}, {13.3571, 52.5247}, {13.3532, 52.5294}, {13.3526, 52.5293}, {13.3434, 52.5319}, {13.3436, 52.5354}, {13.3444, 52.538}, {13.3438, 52.5366}}},
		{Meters: 7532, Seconds: 1312, Line: [][2]float64{{13.4137, 52.5229}, {13.4163, 52.522}, {13.4144, 52.5204}, {13.4083, 52.5175}, {13.4087, 52.5167}, {13.4065, 52.5148}, {13.4011, 52.5113}, {13.4012, 52.5106}, {13.3946, 52.5026}, {13.3943, 52.501}, {13.3957, 52.4984}, {13.395, 52.4962}, {13.3893, 52.4961}, {13.3893, 52.4952}, {13.3868, 52.4914}, {13.386, 52.4882}, {13.3857, 52.4695}, {13.3858, 52.4735}}},
		{Meters: 4188, Seconds: 685, Line: [][2]float64{{13.4137, 52.5229}, {13.414, 52.5231}, {13.4163, 52.522}, {13.415, 52.5209}, {13.4167, 52.5195}, {13.4177, 52.5182}, {13.4181, 52.517}, {13.418, 52.5155}, {13.4239, 52.5135}, {13.4289, 52.5107}, {13.4348, 52.5084}, {13.4393, 52.5053}, {13.4457, 52.503}, {13.4507, 52.5016}, {13.4529, 52.5052}}},
	}
	if err := st.KeepPlace(ctx, start, store.PlaceAt{Lon: drives[0].Line[0][0], Lat: drives[0].Line[0][1], Exact: true}); err != nil {
		return err
	}
	for i, target := range targets {
		d := drives[i%len(drives)]
		end := d.Line[len(d.Line)-1]
		if err := st.KeepPlace(ctx, target, store.PlaceAt{Lon: end[0], Lat: end[1], Exact: true}); err != nil {
			return err
		}
		if err := st.KeepDrive(ctx, start, target, d); err != nil {
			return err
		}
	}
	return nil
}
