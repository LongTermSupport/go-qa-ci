package golden

var notAConstant = "x"

var PointerEntry = []*Exemption{
	&Exemption{"a/", "r", false, false},
}

var FifthField = []Exemption{
	{"a/", "r", false, false, true},
}

var VariableString = []Exemption{
	{"a/", notAConstant, false, false},
}

var CallString = []Exemption{
	{"a/", fmt.Sprint("r"), false, false},
}
