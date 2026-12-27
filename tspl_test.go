package main
import ("image";"strings";"testing")
func TestTSPL(t *testing.T){
 g:=image.NewGray(image.Rect(0,0,10,2))
 for i:=range g.Pix{g.Pix[i]=255}
 g.Pix[0]=0; g.Pix[9]=0; g.Pix[10]=0 // baris0: x0,x9 hitam; baris1: x0 hitam
 s:=Settings{WidthMM:100,HeightMM:150,GapMM:2};s.rapikan()
 out:=string(buatTSPL(g,s))
 if !strings.HasPrefix(out,"SIZE 100 mm,150 mm\r\nGAP 2 mm,0 mm\r\nDIRECTION 0,0\r\nREFERENCE 0,0\r\nDENSITY 0\r\nSPEED 4\r\nCLS\r\nBITMAP 0,0,2,2,0,"){t.Fatal(out[:80])}
 i:=strings.Index(out,"BITMAP 0,0,2,2,0,")+len("BITMAP 0,0,2,2,0,")
 b:=[]byte(out[i:i+4])
 if b[0]!=0x7F||b[1]!=0xBF||b[2]!=0x7F||b[3]!=0xFF{t.Fatalf("%x",b)}
 if !strings.HasSuffix(out,"\r\nPRINT 1,1\r\n"){t.Fatal("print")}
}
