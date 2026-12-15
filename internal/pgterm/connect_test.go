package pgterm

import "testing"

func TestDSN(t *testing.T) {
	c := Connection{Host: "localhost", Port: 5432, Username: "me", Database: "mydb"}
	if got, want := c.dsn(), ` host='localhost' port='5432' user='me' dbname='mydb'`; got != want {
		t.Errorf("without password: got %s, want %s", got, want)
	}
	c.Password = `a b'c\d`
	if got, want := c.dsn(), ` host='localhost' port='5432' user='me' password='a b\'c\\d' dbname='mydb'`; got != want {
		t.Errorf("with password: got %s, want %s", got, want)
	}
}
