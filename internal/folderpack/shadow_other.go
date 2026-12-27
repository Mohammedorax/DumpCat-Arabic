//go:build !windows

package folderpack

import (
	"context"
	"errors"
)

func openShadow(context.Context,string)(string,func() error,error){
	return "",nil,errors.New("لقطات VSS متاحة في ويندوز فقط")
}
