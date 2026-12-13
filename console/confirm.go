package console

// ConfirmToProceed asks for confirmation before a command runs in
// production, the source framework's ConfirmableTrait: it returns true
// at once when production is false or the command was given --force.
// Otherwise it shows an alert and asks; without interaction the answer
// is the default, no, and a cancelled command prints a warning.
func ConfirmToProceed(io *IO, production bool) (bool, error) {
	if !production || io.OptionBool("force") {
		return true, nil
	}
	io.Components().Alert("Application In Production")
	ok, err := io.Confirm("Are you sure you want to run this command?", false)
	if err != nil {
		return false, err
	}
	if !ok {
		io.Components().Warn("Command cancelled.")
	}
	return ok, nil
}
